import { useEffect, useRef, useState } from 'preact/hooks'
import { api, ApiError } from '../api'
import { t, ts } from '../i18n'
import { RESTARTS, useChoice } from '../projectSave'
import { draftKeys, draftOver, dropDrafts, hasDraft } from '../settingsDrafts'
import { useChosen } from '../settingsSave'
import { go, me, projectSandbox, sandbox, toast, toastError } from '../store'
import type { CustomImageDef, CustomImageStatus, Project, SandboxStatus } from '../types'
import { cls } from '../util'
import { IAlert, Spinner } from './icons'
import { ChangedElsewhere, ChoiceSave, Needs, SaveBar, SettingBlock, SettingFailed, SettingField, SettingRow, SettingWay } from './SettingRow'
import { Modal, rich } from './ui'

const EXAMPLE = `RUN apt-get update && apt-get install -y --no-install-recommends \\
      openjdk-21-jdk-headless postgresql-client \\
    && rm -rf /var/lib/apt/lists/*
COPY <<'EOF' /usr/local/share/ca-certificates/company.crt
-----BEGIN CERTIFICATE-----
...
-----END CERTIFICATE-----
EOF
RUN update-ca-certificates`

/** Collie's own image: how its last build went, and building it again. */
function StandardImage() {
  const sb = sandbox.value
  return (
    <>
      <div class="kv">
        <span>{t('Image')}</span>
        <span class="mono small">{sb.image}</span>
        <span>{t('Status')}</span>
        <span>{standardState(sb)}</span>
      </div>
      {sb.error && <div class="error-box">{ts(sb.error)}</div>}
      {sb.log && <pre class="out build-log">{sb.log}</pre>}
      <SettingWay
        busy={sb.building}
        disabled={sb.building}
        label={t('Rebuild (update agents)')}
        hint={t('It gets the newest agents. A container switches to it once nothing is at work in it.')}
        onClick={() => void api('POST', '/api/sandbox/build', { refresh: true }).catch(toastError)}
      />
    </>
  )
}

export function ImageLog({ onClose }: { onClose: () => void }) {
  return (
    <Modal title={t('Agent image')} onClose={onClose} wide>
      <div class="col gap">
        <StandardImage />
      </div>
    </Modal>
  )
}

/** Sidebar footer indicator while the agent image builds or after a failure. */
export function ImageIndicator() {
  const sb = sandbox.value
  const [open, setOpen] = useState(false)
  if (!sb.available) return null
  if (!sb.building && !sb.error) {
    // Admins also see their custom images' builds.
    const imgs = me.value?.admin ? sb.images || [] : []
    const building = imgs.some((x) => x.building)
    if (!building && !imgs.some((x) => x.error)) return null
    return (
      <button class={cls('foot-btn', building ? 'on' : 'err')} onClick={() => go('#/settings/resources?at=agent-images')}>
        {building ? <Spinner size={12} /> : <IAlert size={13} />}
        {building ? t('Building agent image…') : t('Image build failed')}
      </button>
    )
  }
  return (
    <>
      <button class={cls('foot-btn', sb.error ? 'err' : 'on')} onClick={() => setOpen(true)}>
        {sb.building ? <Spinner size={12} /> : <IAlert size={13} />}
        {sb.building ? t('Building agent image…') : t('Image build failed')}
      </button>
      {open && <ImageLog onClose={() => setOpen(false)} />}
    </>
  )
}

/** What a custom image's state means for the projects that run it. */
export function customImageState(st: CustomImageStatus | undefined): { label: string; warn?: boolean } {
  if (!st) return { label: t('Not built yet') }
  if (st.building) return { label: st.ready ? t('Rebuilding… (projects run the previous build)') : t('Building…') }
  if (st.error) return { label: st.ready ? t('Build failed — projects run the previous build') : t('Build failed'), warn: true }
  if (!st.ready) return { label: t('Not built yet') }
  return { label: st.current ? t('Built') : t('Built (older version)') }
}

/** The same in a word or two. */
function imageState(st: CustomImageStatus): string {
  return st.building ? t('Building…') : st.error ? t('Build failed') : customImageState(st).label
}

function standardState(sb: SandboxStatus) {
  return sb.building ? t('Building…') : sb.error ? t('Build failed') : sb.ready ? t('Built') : t('Not built yet')
}

/** The custom image a project runs (undefined: Collie's standard image). */
export function projectImage(p: Project, sb: SandboxStatus): CustomImageStatus | undefined {
  const imgs = sb.images || []
  if (p.image === 'standard') return undefined
  return imgs.find((x) => x.id === p.image) || imgs.find((x) => x.id === sb.defaultImage)
}

// ---------------------------------------------------------------- Settings → Containers and storage

const NEW = ''
/** The key of what is typed for an image: a new one, or one that is there. */
const imageKey = (id: string) => `resources/image/${id || 'new'}`

/** Which image containers run unless their project picks one, Collie's own
 *  and those added to it, each with how it stands. */
export function AgentImages() {
  const sb = sandbox.value
  const imgs = sb.images || []
  // (What was typed for one that is gone goes with it.)
  const ids = imgs.map((x) => x.id).join(' ')
  useEffect(() => {
    for (const k of draftKeys('resources/image')) if (k !== imageKey(NEW) && !imgs.some((x) => k === imageKey(x.id))) dropDrafts(k)
  }, [ids])
  return (
    <SettingBlock at="agent-images" title={t('Agent images')} lead={t('Projects run Collie’s standard image unless you add images of your own on top of it, with what your teams need: packages, your company’s certificates, internal tools. Whoever manages a project picks one in its settings.')}>
      {imgs.length > 0 && <DefaultImage />}
      <SettingRow name={t('Collie standard')} value={sb.error ? <Needs>{standardState(sb)}</Needs> : standardState(sb)}>
        {() => <StandardImage />}
      </SettingRow>
      {imgs.map((im) => (
        <SettingRow key={im.id} name={im.name} value={im.error && !im.building ? <Needs>{imageState(im)}</Needs> : imageState(im)} unsaved={hasDraft(imageKey(im.id))}>
          {(open) => <ImageForm id={im.id} open={open} />}
        </SettingRow>
      ))}
      <SettingRow name={t('New image')} sub={t('Your own steps, on top of Collie’s standard one')} unsaved={hasDraft(imageKey(NEW))}>
        {(open) => <ImageForm id={NEW} open={open} />}
      </SettingRow>
    </SettingBlock>
  )
}

function DefaultImage() {
  const sb = sandbox.value
  const imgs = sb.images || []
  const name = (id: string) => imgs.find((x) => x.id === id)?.name || t('Collie standard')
  const saved = sb.defaultImage || ''
  const c = useChosen('resources/default-image', saved, {
    // (Asked and saved as it is chosen, either way.)
    less: () => true,
    ask: (v) => t('Projects that don’t pick an image, and everyone’s Home, run “{name}” from their next start. Continue?', { name: name(v) }),
    put: async (id, was) => {
      try {
        await api('PATCH', '/api/admin/images', { default: id, was })
        toast(t('Saved'))
        return 'saved'
      } catch (e) {
        if (e instanceof ApiError && e.status === 409) return 'changed'
        toastError(e)
        return 'failed'
      }
    },
  })
  return (
    <SettingField name={t('Default image')} sub={t('For Home, and projects that don’t pick one')}>
      <select class="select" value={c.value} disabled={c.busy} onChange={(e) => c.pick((e.target as HTMLSelectElement).value)}>
        <option value="">{t('Collie standard')}</option>
        {imgs.map((im) => (
          // Everyone's Home would wait for its first build.
          <option key={im.id} value={im.id} disabled={!im.ready}>
            {im.name}
          </option>
        ))}
      </select>
    </SettingField>
  )
}

/** An image's name and its steps, how its build stands, and doing away with
 *  it; or a new one's (id ''). open: its row is. */
function ImageForm({ id, open }: { id: string; open: boolean }) {
  const [def, setDef] = useState<CustomImageDef | null>(id ? null : { id: '', name: '', containerfile: '' })
  const [failed, setFailed] = useState('')
  const [busy, setBusy] = useState('')
  const load = () => {
    if (!id) return
    setFailed('')
    void api<{ images: CustomImageDef[] }>('GET', '/api/admin/images')
      .then((r) => setDef(r.images.find((x) => x.id === id) || null))
      .catch((e) => setFailed(ts(String((e as Error).message || e))))
  }
  useEffect(load, [id])
  const d = draftOver(imageKey(id), { name: def?.name || '', containerfile: def?.containerfile || '' })
  const { name, containerfile } = d.value
  const st = (sandbox.value.images || []).find((x) => x.id === id)
  // Status pushes come only when a build starts or ends: follow its log.
  const [live, setLive] = useState('')
  const follow = !!id && open && !!st?.building
  useEffect(() => {
    if (!follow) return setLive('')
    const tick = () =>
      api<{ status: CustomImageStatus[] }>('GET', '/api/admin/images')
        .then((r) => setLive(r.status.find((x) => x.id === id)?.log || ''))
        .catch(() => {})
    void tick()
    const timer = setInterval(tick, 2000)
    return () => clearInterval(timer)
  }, [follow])
  const log = (st?.building && live) || st?.log
  const logRef = useRef<HTMLPreElement>(null)
  useEffect(() => {
    if (logRef.current) logRef.current.scrollTop = logRef.current.scrollHeight
  }, [log])

  const act = async (what: string, fn: () => Promise<void>) => {
    setBusy(what)
    try {
      await fn()
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  const save = (was = d.was) =>
    act('save', async () => {
      const typed = d.value
      let saved: CustomImageDef
      try {
        saved = await (id ? api<CustomImageDef>('PUT', `/api/admin/images/${id}`, { ...typed, was }) : api<CustomImageDef>('POST', '/api/admin/images', typed))
      } catch (e) {
        // (What it is now is shown next to what is typed.)
        if (e instanceof ApiError && e.status === 409 && e.data?.now) return setDef(e.data.now)
        throw e
      }
      if (id) setDef(saved)
      d.done(typed, { name: saved.name, containerfile: saved.containerfile })
      toast(id ? t('Saved') : t('Created {name}.', { name: saved.name }))
    })
  const remove = () => {
    if (!confirm(t('Delete the image “{name}”?\n\nProjects that use it switch to the default image the next time they start.', { name: def?.name || '' }))) return
    void act('delete', async () => {
      await api('DELETE', `/api/admin/images/${id}`)
      toast(t('Deleted'))
    })
  }

  if (failed) return <SettingFailed onRetry={load}>{failed}</SettingFailed>
  if (!def) return <Spinner />
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (d.dirty && name.trim() && !busy) void save()
      }}
    >
      {st && imageState(st) !== customImageState(st).label && <p class={cls('small', st.error && !st.building ? 'warn' : 'dim')}>{customImageState(st).label}</p>}
      {st?.error && <div class="error-box">{ts(st.error)}</div>}
      <label class="field">
        <span class="field-l">{t('Name')}</span>
        <input class="input" value={name} maxLength={60} placeholder={t('e.g. Android, Data science')} onInput={(e) => d.set({ name: (e.target as HTMLInputElement).value, containerfile })} />
      </label>
      <label class="field">
        <span class="field-l">Containerfile</span>
        <textarea class="input mono sr-long image-edit" rows={8} spellcheck={false} value={containerfile} placeholder={EXAMPLE} onInput={(e) => d.set({ name, containerfile: (e.target as HTMLTextAreaElement).value })} />
      </label>
      <p class="dim small">
        {rich(
          t('Added on top of Collie’s standard image, so no {from} line is needed. The steps run as root while building; agents still run as the server user. A multi-stage build ends with {base}.'),
          { from: <code>FROM</code>, base: <code>{'FROM ${COLLIE_BASE}'}</code> },
        )}
      </p>
      {id && d.changed && busy !== 'save' ? (
        <ChangedElsewhere
          busy={!!busy}
          now={
            <>
              <b>{def.name}</b>
              <pre class="out">{def.containerfile}</pre>
            </>
          }
          onTake={d.drop}
          onSave={() => void save({ name: def.name, containerfile: def.containerfile })}
        />
      ) : (
        <SaveBar dirty={d.dirty} ready={!!name.trim()} busy={!!busy} onDrop={d.drop} label={id ? t('Save & build') : t('Create & build')} />
      )}
      {log && (
        <pre ref={logRef} class="out build-log">
          {log}
        </pre>
      )}
      {id && (
        <>
          <SettingWay busy={busy === 'build' || st?.building} disabled={!!busy || st?.building} label={t('Rebuild')} hint={t('Build again without the cache, to get newer packages')} onClick={() => void act('build', () => api('POST', `/api/admin/images/${id}/build`))} />
          <SettingWay danger busy={busy === 'delete'} disabled={!!busy} label={t('Delete…')} hint={t('Projects that use it switch to the default image.')} onClick={remove} />
        </>
      )}
    </form>
  )
}

/** What a project's containers run, as its row says it: which one, and how it stands. */
export function projectImageText(p: Project, image = p.image || ''): { name: string; run: string; state: { label: string; warn?: boolean } } {
  const sb = projectSandbox(p)
  const run = projectImage({ ...p, image }, sb)
  return { name: imageName(sb, image), run: run?.name || t('Collie standard'), state: run ? customImageState(run) : { label: standardState(sb), warn: !!sb.error } }
}
const imageName = (sb: SandboxStatus, c: string) =>
  c === '' ? t('Default ({name})', { name: sb.images?.find((x) => x.id === sb.defaultImage)?.name || t('Collie standard') }) : c === 'standard' ? t('Collie standard') : sb.images?.find((x) => x.id === c)?.name || c

/** On a project's Settings, for those who manage it: which image its
 *  containers run. A container switches when it next restarts, once nothing is
 *  at work in it (see PendingBanner): agents at work aren't stopped. */
export function ProjectImage({ p }: { p: Project }) {
  const sb = projectSandbox(p)
  const c = useChoice(p, 'image', p.image || '', { said: RESTARTS() })
  const { run, state } = projectImageText(p, c.value)
  const list = ['', 'standard', ...(sb.images || []).map((x) => x.id)]
  if (!list.includes(c.value)) list.push(c.value)
  return (
    <>
      <select class="select" value={c.value} aria-label={t('Agent image')} onChange={(e) => c.pick((e.target as HTMLSelectElement).value)}>
        {list.map((x) => (
          <option key={x} value={x}>
            {imageName(sb, x)}
          </option>
        ))}
      </select>
      <p class={cls('small', state.warn ? 'warn' : 'dim')}>
        {run} · {state.label}
      </p>
      <ChoiceSave c={c} now={imageName(sb, p.image || '')} />
      <p class="dim small">
        {me.value?.admin
          ? rich(t('Images are defined in {link}.'), { link: <a href="#/settings/resources?at=agent-images">{t('Settings → Containers and storage → Agent images')}</a> })
          : t('Admins define the images; whoever manages the project picks one.')}
      </p>
    </>
  )
}
