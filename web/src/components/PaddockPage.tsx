// A paddock's page in Settings (Settings → Paddocks → a paddock): what each
// member chooses for themselves there, then what holds for the whole
// paddock, which its owner decides (a group's owners), each in a row of its
// own that says what it is set to and is saved by itself. The rows of
// Settings' topics lead here, to that row. What one may not change is said,
// and not offered; the server decides, and asks for my passkey for what lets
// more out.
import { useEffect, useRef, useState } from 'preact/hooks'
import type { Paddock, PaddockBring, PaddockEnv, PaddockGitHub } from '../types'
import { api, ApiError } from '../api'
import { t } from '../i18n'
import { askMyClaude, myClaude } from '../myClaude'
import { paddockKey, paddockMine } from '../paddockSave'
import { dropDrafts, hasDraft } from '../settingsDrafts'
import { type Saved, useChosen } from '../settingsSave'
import { answerRules, claudeMissing, desktop, go, groupById, loadPaddockSignIns, paddocks, paddockSignIns, projects, sandbox, toast, toastError } from '../store'
import { Ago } from './Ago'
import { claudeUseText, PaddockClaudeAccount, useClaudeUse } from './ClaudeAccounts'
import { EnvEditor } from './Editors'
import { askMyGitHub, CommitsBy, connName, GitHubFit, GitHubTokenModal, isToken, myGitHub, TokenInstead, useGitHubUse, useText, type GitHubUse, type MyGitHub } from './GitHub'
import { AnswerRules, AnswersLead, askAnswerRules, paddockRules, rulesText, rulesUnsaved } from './HomeAnswers'
import { HomeGpuRow } from './HomeGpu'
import { IHome, IPlus, Spinner } from './icons'
import { networkText, openInPaddock } from './NetworkSettings'
import { BringRow, ConnectorsRow, Failed, GroupPluginsRow, usePins } from './PaddockBring'
import { openPaddockHome } from './Paddocks'
import { AllowConnectorsRow, AllowOwnRow, GitHubRuleRow, HomeNetworkRow, HostsRow, NameRow, OwnersRow, SecretsRow } from './PaddockShared'
import { runsText } from './ProjectRuns'
import { ChoiceSave, Needs, SettingBlock, SettingFixed, SettingLink, SettingRow } from './SettingRow'
import { PaddockSignInRows } from './SettingsAccounts'
import { rich } from './ui'

/** How long the page waits for what its rows say, before it is drawn without. */
const WAIT = 4000

/** Whose it is, and what is in it. */
export function paddockLead(pd: Paddock): string {
  const group = pd.ownerGroup ? groupById.value.get(pd.ownerGroup) : undefined
  const members = Object.keys(group?.members || {}).length
  return [pd.ownerGroup ? t('The paddock of the group {name}', { name: group?.name || '' }) : t('Your paddock'), members > 0 && (members === 1 ? t('1 member') : t('{n} members', { n: members }))].filter(Boolean).join(' · ')
}
export const projectsIn = (pd: Paddock) => projects.value.filter((p) => p.paddock === pd.id && !p.home)

export function PaddockPageOf({ pd }: { pd: Paddock }) {
  const mine = paddockMine(pd)
  const group = !!pd.ownerGroup
  const inIt = projectsIn(pd)
  const isolated = sandbox.value.available
  const withSignIns = isolated && !desktop.value

  const [env, setEnv] = useState<PaddockEnv | null>(null)
  const [bring, setBring] = useState<PaddockBring | null>(null)
  const pins = usePins(pd)
  // (Which there are alone: their values are asked for once the row is opened.)
  const loadEnv = () => api<PaddockEnv>('GET', `/api/paddocks/${pd.id}/env?names=1`).then(setEnv)
  const loadBring = async () => isolated && setBring(await api<PaddockBring>('GET', `/api/paddocks/${pd.id}/bring`))
  const loadPins = async () => void (isolated && (await pins.load()))
  const reload = (f: () => Promise<unknown>) => () => void f().catch(() => {})
  // The rows come all at once, when it is known what they say: nothing comes
  // in above what one is looking at.
  const [answered, setAnswered] = useState(false)
  const [ready, setReady] = useState(false)
  // (Every change of my accounts reaches the page as a new claudeMissing.)
  const accounts = useRef<Promise<unknown>>(null)
  useEffect(() => void (accounts.current = askMyClaude().catch(() => {})), [claudeMissing.value])
  useEffect(() => {
    let here = true
    const timer = setTimeout(() => here && setReady(true), WAIT)
    void Promise.allSettled([accounts.current, askMyGitHub(), askAnswerRules(), loadEnv(), loadBring(), loadPins(), withSignIns && !paddockSignIns.value[pd.id] && loadPaddockSignIns(pd.id)]).then(() => here && setAnswered(true))
    return () => {
      here = false
      clearTimeout(timer)
    }
  }, [])
  // (Again when what may come in is changed, here or on another device.)
  const allowed = `${!!pd.allowOwn} ${!!pd.allowConnectors} ${(pd.groupPlugins || []).join()}`
  useEffect(() => {
    if (!ready) return
    for (const f of [loadBring, loadPins]) reload(f)()
  }, [allowed])

  const claude = myClaude.value
  const claudeUsed = useClaudeUse('paddocks', pd.id)
  const gh = myGitHub.value
  const chosen = gh?.paddocks?.[pd.id] || ''
  const ghUsed = useGitHubUse('paddocks', pd.id, `${chosen} ${!!pd.githubFitOnly}`)
  useEffect(() => {
    if (answered && (!claude || claudeUsed !== undefined) && ghUsed !== undefined) setReady(true)
  }, [answered, !claude || claudeUsed !== undefined, ghUsed !== undefined])
  if (!ready) return <Spinner />

  const unsaved = (what: string) => hasDraft(paddockKey(pd, what))
  const cl = claudeUsed ? claudeUseText(claudeUsed, claude?.accounts || []) : {}
  const hub = ghUsed ? useText(ghUsed, gh?.conns || []) : {}
  const n = env?.keys.length
  return (
    <>
      <button type="button" class="btn pd-open-home" onClick={() => openPaddockHome(pd.id)}>
        <IHome size={15} /> {t('Open Home · {name}', { name: pd.name })}
      </button>

      <SettingBlock title={t('Just for you')} lead={group ? t('For your agents in its Home and projects. The other members choose their own; nobody sees yours.') : t('For your agents in its Home and projects. What is set for elsewhere stays out.')}>
        {withSignIns && (
          <SettingRow at="claude" name={t('Claude account')} sub={cl.why} value={cl.value}>
            {() => <PaddockClaudeAccount paddock={pd.id} onPicked={reload(loadEnv)} />}
          </SettingRow>
        )}
        {withSignIns && (paddockSignIns.value[pd.id] ? <PaddockSignInRows pd={pd.id} /> : <SettingFixed name="Codex · Antigravity · OpenCode" sub={t('This can’t be read right now.')} value="" />)}
        <SettingRow at="github" name={t('GitHub connection')} sub={hub.why} value={hub.value} unsaved={unsaved('github')}>
          {(open) => (gh ? <MyConnection pd={pd} gh={gh} used={ghUsed} open={open} /> : <Failed />)}
        </SettingRow>
        <SettingRow at="env" name={t('Environment variables')} sub={t('My environment doesn’t reach in here')} value={n === undefined ? undefined : !n ? t('None') : n === 1 ? t('1 variable') : t('{n} variables', { n })} unsaved={unsaved('env')}>
          {() => <MyVariables pd={pd} env={env} onSaved={reload(loadEnv)} />}
        </SettingRow>
        {isolated && <BringRow pd={pd} mine={mine} view={bring} onView={setBring} pins={pins} />}
        {isolated && <ConnectorsRow pd={pd} mine={mine} view={bring} onView={setBring} />}
        <SettingRow at="home-answers" name={t('Questions Home may answer for you')} value={answerRules.value ? rulesText(paddockRules(pd.id).length) : undefined} unsaved={rulesUnsaved({ paddock: pd.id })}>
          {() => (
            <>
              <p class="dim small">
                <AnswersLead />
              </p>
              <div class="sb-rows">
                <AnswerRules paddock={pd.id} />
              </div>
            </>
          )}
        </SettingRow>
        <HomeGpuRow paddock={pd.id} />
      </SettingBlock>

      <SettingBlock title={t('The whole paddock')} lead={mine ? (group ? t('You decide these for every member, with the group’s other owners.') : t('What this paddock lets in and out.')) : t('The group’s owners decide these.')}>
        <HomeNetworkRow pd={pd} mine={mine} />
        <HostsRow pd={pd} mine={mine} />
        <GitHubRuleRow pd={pd} mine={mine} />
        <OwnersRow pd={pd} mine={mine} />
        {isolated && <AllowOwnRow pd={pd} mine={mine} />}
        {isolated && <AllowConnectorsRow pd={pd} mine={mine} />}
        {isolated && group && <GroupPluginsRow pd={pd} mine={mine} pins={pins} />}
        {isolated && <SecretsRow pd={pd} mine={mine} />}
        <NameRow pd={pd} mine={mine} />
      </SettingBlock>

      <SettingBlock at="projects" title={t('Projects')} lead={t('Move one in or out from its Settings → Paddock.')}>
        {!inIt.length && <SettingFixed name={t('None yet.')} value="" />}
        {inIt.map((p) => (
          <SettingLink key={p.id} name={p.name} value={p.runtime !== 'container' ? <Needs>{runsText(p)}</Needs> : openInPaddock(p) ? <Needs>{networkText(p)}</Needs> : networkText(p)} unsaved={hasDraft(`projects/${p.id}`)} href={`#/p/${p.id}/settings?at=${p.runtime === 'container' ? 'network' : 'runtime'}`} />
        ))}
      </SettingBlock>

      {mine && (
        <div class="sb-rows">
          {inIt.length > 0 ? (
            <SettingFixed at="delete" name={t('Delete the paddock')} sub={t('Move its projects out first')} value="" />
          ) : (
            <SettingLink at="delete" danger name={t('Delete the paddock')} sub={t('With its Homes: every member’s conversations and notes there')} onClick={() => void remove(pd)} />
          )}
        </div>
      )}
      {pd.updatedAt > 0 && (
        <p class="dim small sb-lead">
          <Ago at={pd.updatedAt} says={(ago) => t('updated {ago}', { ago })} />
        </p>
      )}
    </>
  )
}

async function remove(pd: Paddock) {
  if (!confirm(t('Delete the paddock {name}?\n\nIts Homes are deleted with it: every member’s conversations there, its workspace and its memory. Its epics stay, for people.', { name: pd.name }))) return
  try {
    await api('DELETE', `/api/paddocks/${pd.id}`)
    toast(t('Paddock {name} deleted', { name: pd.name }))
    dropDrafts(`paddocks/${pd.id}`)
    paddocks.value = paddocks.value.filter((x) => x.id !== pd.id)
    go('#/settings/paddocks', { replace: true })
  } catch (e) {
    toastError(e)
  }
}

/** My GitHub connection there, and how the one chosen fits: only while the
 *  row is open, as it may ask GitHub. */
function MyConnection({ pd, gh, used, open }: { pd: Paddock; gh: MyGitHub; used: GitHubUse | null | undefined; open: boolean }) {
  const saved = gh.paddocks?.[pd.id] || ''
  const [adding, setAdding] = useState(false)
  const [fit, setFit] = useState<PaddockGitHub | null>(null)
  const [checking, setChecking] = useState(false)
  const c = useChosen(paddockKey(pd, 'github'), saved, {
    less: (v) => !v,
    put: async (id, was): Promise<Saved> => {
      try {
        await api<PaddockGitHub>('PUT', `/api/paddocks/${pd.id}/github`, { id: id || 'none', was })
        toast(t('Saved — applies to agents and shells started from now on'))
        await askMyGitHub()
        return 'saved'
      } catch (e) {
        if (e instanceof ApiError && e.status === 409 && e.data?.now) {
          await askMyGitHub().catch(() => {})
          return 'changed'
        }
        toastError(e)
        return 'failed'
      }
    },
  })
  const conns = gh.conns || []
  const id = c.value
  const known = conns.some((x) => x.id === id)
  const nameOf = (x: string) => {
    const conn = conns.find((y) => y.id === x)
    return conn ? connName(conn) : t('None')
  }
  const owners = (pd.githubOwners || []).join()
  const now = useRef('')
  const check = (again = false) => {
    now.current = id
    setFit(null)
    if (!known) return setChecking(false)
    setChecking(true)
    api<PaddockGitHub>('GET', `/api/paddocks/${pd.id}/github?conn=${encodeURIComponent(id)}${again ? '&check=1' : ''}`)
      .then((f) => now.current === id && setFit(f))
      .catch(toastError)
      .finally(() => now.current === id && setChecking(false))
  }
  useEffect(() => void (open && check()), [open, id, known, owners, !!pd.githubFitOnly])
  return (
    <>
      <p class="dim small">{t('This paddock’s Home and its projects whose connection is “The paddock’s” use it. A project here can have one of its own instead; one chosen for it before it moved in was dropped with the move.')}</p>
      {conns.length > 0 ? (
        <select class="select" value={known ? id : ''} aria-label={t('GitHub connection')} disabled={c.busy} onChange={(e) => c.pick((e.target as HTMLSelectElement).value)}>
          <option value="">{t('None')}</option>
          {conns.map((x) => (
            <option key={x.id} value={x.id} disabled={!!x.broken}>
              {connName(x)}
            </option>
          ))}
        </select>
      ) : (
        <p class="warn small">
          {t('Not connected to GitHub.')} <a href="#/settings/github?at=github">{t('Connect')}</a>
        </p>
      )}
      {checking && <Spinner size={13} />}
      {fit && <GitHubFit f={fit} onCheck={() => check(true)} />}
      <ChoiceSave c={c} now={nameOf(saved)} />
      <TokenInstead u={used} />
      {conns.length > 0 && <CommitsBy d={gh} conn={id} used={used} />}
      {!id && !isToken(used) && <p class="dim small">{t('Agents here get no GitHub token from Collie: they can’t clone or push private repositories.')}</p>}
      <div>
        <button type="button" class="link-btn pd-add" aria-haspopup="dialog" onClick={() => setAdding(true)}>
          <IPlus size={12} /> {t('Add a token connection (fine-grained: it can be limited to one organization)')}
        </button>
      </div>
      {adding && (
        <GitHubTokenModal
          named
          label={pd.name}
          onClose={() => setAdding(false)}
          onDone={(text, conn) => {
            toast(text)
            void askMyGitHub()
              .catch(() => {})
              .then(() => c.pick(conn.id))
          }}
        />
      )}
    </>
  )
}

/** My variables there, instead of My environment. */
function MyVariables({ pd, env, onSaved }: { pd: Paddock; env: PaddockEnv | null; onSaved: () => void }) {
  return (
    <>
      <p class="dim small">{rich(t('One KEY=VALUE to a line, for your agents and shells in this paddock, such as {var}.'), { var: <code>ACME_API_KEY</code> })}</p>
      <EnvEditor url={`/api/paddocks/${pd.id}/env`} draft={paddockKey(pd, 'env')} was label={t('Environment variables (this paddock)')} placeholder={'ACME_API_KEY=…'} note={t('Saved — applies to agents and shells started from now on')} onSaved={onSaved} />
      {!!env?.fromMine.length && <p class="dim small">{t('From My environment, only your agents’ own sign-in and model settings come in: {keys}.', { keys: env.fromMine.join(', ') })}</p>}
      {!!env?.accountLeft?.length && <p class="dim small">{t('Your Claude account’s other variables don’t come in either: {keys}.', { keys: env.accountLeft.join(', ') })}</p>}
    </>
  )
}
