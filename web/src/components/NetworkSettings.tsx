import { useEffect, useState } from 'preact/hooks'
import type { NetEntry, Project } from '../types'
import { api, ApiError } from '../api'
import { draftKey, takeProject, useChoice, useProjectSave, WORKING } from '../projectSave'
import { draftOver } from '../settingsDrafts'
import { projectById, projectSandbox, toast, toastError } from '../store'
import { cls } from '../util'
import { Ago } from './Ago'
import { IAlert, ICheck, IX, Spinner } from './icons'
import { ChangedElsewhere, ChoiceSave, SaveBar } from './SettingRow'
import { Segmented, rich } from './ui'
import { t } from '../i18n'

type Mode = '' | 'allowlist'

const lines = (s: string) =>
  s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
const text = (l?: string[]) => (l || []).join('\n')
const hosts = (n: number) => (n === 1 ? t('Allowlist, 1 host') : t('Allowlist, {n} hosts', { n }))

/** What the project's containers can connect to, in a word or two. */
export const networkText = (p: Project) => (p.network === 'allowlist' ? hosts(p.netAllow?.length || 0) : t('Whole internet'))
/** Its paddock keeps Home in, and not its agents. */
export const openInPaddock = (p: Project) => !p.elsewhere && !!p.paddock && p.runtime === 'container' && p.network !== 'allowlist'
export const OpenInPaddock = () => (
  <p class="warn small">
    <IAlert size={12} /> {t('Sessions in this project can still reach the whole internet: the paddock walls off Home, not them. For a customer’s work, put the project on an allowlist (Network).')}
  </p>
)

/** What an isolated project's containers can connect to: the internet, or
 *  only an allowlist. open: its row is, and it shows what they tried last. */
export function NetworkSettings({ p, active, open }: { p: Project; active: boolean; open: boolean }) {
  const sb = projectSandbox(p)
  const listed = p.network === 'allowlist'
  const mode = useChoice(p, 'network', (p.network || '') as Mode, {
    less: (v) => v === 'allowlist',
    ask: active ? WORKING() : undefined,
    said: t('Saved — the project’s containers restart with the new network'),
    // An allowlist that is still empty starts with what most projects need.
    also: (v) => (v === 'allowlist' && !p.netAllow?.length && sb.netSuggested?.length ? [{ netAllow: sb.netSuggested }, { netAllow: [] }] : [{}, {}]),
  })
  return (
    <>
      <Segmented<Mode>
        value={mode.value}
        onChange={mode.pick}
        options={[
          { value: '', label: t('Internet') },
          { value: 'allowlist', label: t('Allowlist only') },
        ]}
      />
      <p class="dim small">
        {mode.value === 'allowlist'
          ? t('Agents and terminals reach only the hosts below and the agents’ own services, through Collie’s proxy. Tools that use the HTTPS_PROXY variable work (curl, git over https, npm, pip, Go, browsers); SSH and other direct connections can’t get out.')
          : t('Agents and terminals can reach any host on the internet, but not your LAN, tailnet or this server.')}
      </p>
      {openInPaddock(p) && <OpenInPaddock />}
      <ChoiceSave c={mode} now={networkText(p)} />
      {listed && mode.value === 'allowlist' && <Hosts p={p} />}
      <p class="dim small">{t('Changes to the list apply right away. Switching between Internet and an allowlist restarts the project’s containers.')}</p>
      {listed && <Recent p={p} open={open} />}
    </>
  )
}

/** The hosts on the allowlist. */
function Hosts({ p }: { p: Project }) {
  const sb = projectSandbox(p)
  const saved = text(p.netAllow)
  const d = draftOver(draftKey(p, 'hosts'), saved)
  const { busy, save } = useProjectSave(p)
  const dirty = d.dirty && text(lines(d.value)) !== saved
  const put = async (over: string) => {
    const typed = d.value
    if ((await save({ netAllow: lines(typed) }, { netAllow: lines(over) }, t('Saved — applies right away'))) === 'saved') d.done(typed, text(projectById.value.get(p.id)?.netAllow))
  }
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty) void put(d.was)
      }}
    >
      <textarea
        class="input mono env-edit"
        rows={8}
        spellcheck={false}
        autocapitalize="off"
        autocorrect="off"
        aria-label={t('Hosts agents may reach')}
        value={d.value}
        placeholder={'github.com\n*.githubusercontent.com\nregistry.npmjs.org'}
        onInput={(e) => d.set((e.target as HTMLTextAreaElement).value)}
      />
      {d.changed && !busy ? <ChangedElsewhere now={saved || t('Empty')} busy={busy} onTake={d.drop} onSave={() => void put(saved)} /> : <SaveBar dirty={dirty} busy={busy} onDrop={d.drop} />}
      <p class="dim small">
        {rich(t('One per line: {a} (that host), {b} (its subdomains), {c} (one port), or an IP address or range. Private addresses, such as a NAS, can be reached only when listed by address.'), {
          a: <code>example.com</code>,
          b: <code>*.example.com</code>,
          c: <code>example.com:443</code>,
        })}
      </p>
      <details class="small dim">
        <summary>{t('Always allowed: the agents’ own services')}</summary>
        <span class="net-own mono">{(sb.netAgents || []).join('  ')}</span>
        <p>{t('Also Amazon Bedrock (bedrock-runtime and bedrock in the account’s region) for members whose Claude account uses it.')}</p>
        <p>{t('And Google’s, for members who use Antigravity or Claude on Vertex AI. Google’s front passes a request for any Google service on at each of its names (Cloud Storage among them), so only those members’ containers get them.')}</p>
      </details>
    </form>
  )
}

/** What the containers connected to last, and what was blocked: it can be allowed there. */
function Recent({ p, open }: { p: Project; open: boolean }) {
  const [recent, setRecent] = useState<NetEntry[] | null>(null)
  const [busy, setBusy] = useState('')
  useEffect(() => {
    if (!open) return
    const load = () =>
      api<{ recent: NetEntry[] }>('GET', `/api/projects/${p.id}/network`)
        .then((r) => setRecent(r.recent))
        .catch(() => {})
    load()
    const timer = setInterval(load, 5000)
    return () => clearInterval(timer)
  }, [p.id, open])
  const allow = async (host: string) => {
    setBusy(host)
    try {
      // Onto the list as it is on the server: again, if another device has
      // changed it meanwhile.
      for (let was = p.netAllow || [], n = 0; ; n++) {
        const netAllow = was.includes(host) ? was : [...was, host]
        try {
          const now = await api<Project>('PATCH', `/api/projects/${p.id}`, { netAllow, was: { netAllow: was } })
          takeProject(p.id, ['netAllow'], now)
          // (What is being typed gets it too, or Save would take it out again.)
          draftOver(draftKey(p, 'hosts'), text(was)).over(text(now.netAllow), (v) => (lines(v).includes(host) ? v : v.replace(/\s*$/, v.trim() ? '\n' : '') + host))
          break
        } catch (e) {
          if (n > 2 || !(e instanceof ApiError && e.status === 409 && e.data?.now)) throw e
          was = e.data.now.netAllow || []
        }
      }
      toast(t('Allowed {host}', { host }))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy('')
    }
  }
  return (
    <section class="col gap">
      <h3 class="net-h">{t('Recent connections')}</h3>
      {recent === null ? (
        <Spinner />
      ) : recent.length === 0 ? (
        <p class="dim small">{t('None since Collie started.')}</p>
      ) : (
        <div>
          {recent.slice(0, 40).map((e) => (
            <div key={`${e.host}:${e.port}:${e.blocked || ''}`} class="row gap list-row">
              <span class={cls('net-mark', e.blocked ? 'err' : 'ok')}>{e.blocked ? <IX size={13} /> : <ICheck size={13} />}</span>
              <span class="grow small mono ellipsis">
                {e.host}
                {e.port !== 443 && e.port !== 80 && <span class="dim">:{e.port}</span>}
              </span>
              <span class="dim small">
                {e.count > 1 && `×${e.count} · `}
                <Ago at={e.last} />
              </span>
              {e.blocked === 'list' && (
                <button type="button" class="btn small" disabled={!!busy} onClick={() => allow(e.host)}>
                  {busy === e.host && <Spinner size={12} />} {t('Allow')}
                </button>
              )}
              {e.blocked === 'address' && <span class="dim small">{t('private address')}</span>}
              {e.blocked === 'tls' && <span class="dim small">{e.asked ? t('asked for {name}', { name: e.asked }) : t('not TLS for this host')}</span>}
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
