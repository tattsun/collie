// The GPU of my Home's container (session.PatchProject): a row on How agents
// work for the Home outside paddocks, and one on a paddock's page for my Home
// there. A Home has no Settings of its own. Only an admin gives their Home
// one, and nobody else sees it, so whoever has one can take it away, admin or
// not. It never stops a Home at work: its container restarts once nothing is.
import { api } from '../api'
import { t } from '../i18n'
import { saveProject } from '../projectSave'
import { hasDraft } from '../settingsDrafts'
import { useChosen } from '../settingsSave'
import { homeProject, me, paddockHomes, sandbox, toastError } from '../store'
import type { Project } from '../types'
import { PendingBanner } from './Pending'
import { GpuChoice } from './ProjectRuns'
import { SettingBlock, SettingRow } from './SettingRow'

/** My Home in a paddock ('' outside them). In one, it is made on first use. */
const homeIn = (paddock: string) => (paddock ? paddockHomes.value.find((h) => h.paddock === paddock) : homeProject.value) || undefined

/** Whether there is a GPU to give my Home there, or to take away from it:
 *  not where it runs on the server itself. */
export function hasHomeGpu(paddock = ''): boolean {
  const h = homeIn(paddock)
  if (h ? h.runtime !== 'container' : !paddock) return false
  return !!h?.gpu || (!!me.value?.admin && !!sandbox.value.gpus?.length)
}

export function HomeGpuRow({ paddock = '' }: { paddock?: string }) {
  if (!hasHomeGpu(paddock)) return null
  const h = homeIn(paddock)
  const draft = paddock ? `paddocks/${paddock}/home-gpu` : 'behavior/home-gpu'
  return (
    <SettingRow at="home-gpu" name={t('GPU for Home')} sub={h?.pending?.length ? t('waiting to restart') : undefined} value={h?.gpu || t('None')} unsaved={hasDraft(draft)}>
      {() => <HomeGpu h={h} paddock={paddock} draft={draft} />}
    </SettingRow>
  )
}

function HomeGpu({ h, paddock, draft }: { h?: Project; paddock: string; draft: string }) {
  const admin = !!me.value?.admin
  const c = useChosen(draft, h?.gpu || '', {
    less: (v) => !v,
    ask: () => (admin ? undefined : t('Take the GPU away from Home? Only an admin can give their Home one, so you can’t choose it again.')),
    put: async (gpu, was) => {
      try {
        const id = h?.id || (await api<Project>('POST', `/api/paddocks/${paddock}/home`)).id
        return await saveProject(id, { gpu }, { gpu: was }, t('Saved — Home applies it when it next restarts'))
      } catch (e) {
        toastError(e)
        return 'failed'
      }
    },
  })
  return (
    <>
      {h && <PendingBanner p={h} />}
      <GpuChoice c={c} label={t('GPU for Home')} saved={h?.gpu} gpus={admin ? sandbox.value.gpus || [] : []} there={sandbox.value.gpus || []}>
        <p class="dim small">{t('Home’s container gets this GPU of the server’s, shared with every project and Home that has it. Your Home agent then reaches the GPU’s kernel driver, so give it one only if you trust what Home reads and runs.')}</p>
        <p class="dim small">{t('It applies when Home’s container next restarts: by itself, once nothing is at work in Home. Until then you can restart it here. Conversations go on with your next message.')}</p>
        {!admin && <p class="dim small">{t('Only an admin can give their Home a GPU. You can take yours away.')}</p>}
      </GpuChoice>
    </>
  )
}

/** On How agents work: for the Home outside paddocks. */
export function HomeContainer() {
  if (!hasHomeGpu()) return null
  return (
    <SettingBlock title={t('Home’s container')} lead={paddockHomes.value.length > 0 && t('For the Home outside paddocks. A paddock’s Home has its own, on the paddock’s page.')}>
      <HomeGpuRow />
    </SettingBlock>
  )
}
