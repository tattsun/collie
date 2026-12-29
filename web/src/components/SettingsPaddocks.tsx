// Settings → Paddocks: mine and my groups', each leading to its own page,
// where all that is set for it is (PaddockPage.tsx), and making another one.
import { useState } from 'preact/hooks'
import { api } from '../api'
import { t } from '../i18n'
import { draftOf, dropDrafts, hasDraft } from '../settingsDrafts'
import { go, groups, paddockById, paddocks, sandbox, stateLoaded, toast, toastError } from '../store'
import type { Paddock } from '../types'
import { networkText, openInPaddock } from './NetworkSettings'
import { paddockLead, PaddockPageOf, projectsIn } from './PaddockPage'
import { homeNetText, HostsField } from './PaddockShared'
import { IBack } from './icons'
import { Needs, SaveBar, SettingBlock, SettingFixed, SettingLink, SettingRow } from './SettingRow'

export function PaddocksTopic() {
  const sorted = [...paddocks.value].sort((a, b) => a.name.localeCompare(b.name))
  const blocks = [
    { id: '', title: t('Your paddocks'), list: sorted.filter((pd) => !pd.ownerGroup) },
    ...groups.value.map((g) => ({ id: g.id, title: t('Group {name}', { name: g.name }), list: sorted.filter((pd) => pd.ownerGroup === g.id) })),
  ].filter((b) => b.list.length)
  return (
    <>
      {blocks.map((b) => (
        <SettingBlock key={b.id} at="paddocks" title={b.title}>
          {b.list.map((pd) => (
            <PaddockLink key={pd.id} pd={pd} />
          ))}
        </SettingBlock>
      ))}
      {!blocks.length && (
        <div class="sb-rows" data-at="paddocks">
          <SettingFixed name={t('No paddocks yet')} sub={t('In one, you have a Home of its own, which sees only its projects. Your other Homes don’t see them. You still see everything in Collie.')} value="" />
        </div>
      )}
      <NewPaddock />
    </>
  )
}

function PaddockLink({ pd }: { pd: Paddock }) {
  const list = projectsIn(pd)
  const open = list.filter((p) => p.runtime !== 'container' || openInPaddock(p))
  const n = list.length
  return (
    <SettingLink
      name={pd.name}
      sub={
        <>
          {[n === 1 ? t('1 project') : t('{n} projects', { n }), t('Its Home: {network}', { network: homeNetText(pd) })].join(' · ')}
          {/* (What its projects reach is what its walls don't hold.) */}
          {open.length > 0 && (
            <>
              <br />
              <Needs>{open.length === 1 ? `${open[0].name}: ${networkText(open[0])}` : t('{n} projects on the whole internet', { n: open.length })}</Needs>
            </>
          )}
        </>
      }
      unsaved={hasDraft(`paddocks/${pd.id}`)}
      href={`#/settings/paddocks/${pd.id}`}
    />
  )
}

const lines = (s: string) =>
  s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)

const NEW = 'paddocks/new'

function NewPaddock() {
  const [busy, setBusy] = useState(false)
  const owned = groups.value.filter((g) => g.myRole === 'owner')
  const d = draftOf(NEW, { name: '', group: '', hosts: '' })
  if (!sandbox.value.available)
    return (
      <div class="sb-rows">
        <SettingFixed at="new-paddock" name={t('New paddock')} sub={t('Paddocks need containers (Podman) on the server.')} value="" />
      </div>
    )
  const { name, group, hosts } = d.value
  const set = (v: Partial<typeof d.value>) => d.set({ ...d.value, ...v })
  const create = async () => {
    setBusy(true)
    try {
      const pd = await api<Paddock>('POST', '/api/paddocks', { name: name.trim(), group, netAllow: lines(hosts) })
      if (!paddocks.value.some((x) => x.id === pd.id)) paddocks.value = [...paddocks.value, pd]
      dropDrafts(NEW)
      toast(t('Paddock {name} made', { name: pd.name }))
      go(`#/settings/paddocks/${pd.id}`)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div class="sb-rows">
      <SettingRow at="new-paddock" name={t('New paddock')} value="" unsaved={hasDraft(NEW)} open={!paddocks.value.length}>
        {() => (
          <form
            class="col gap"
            onSubmit={(e) => {
              e.preventDefault()
              if (name.trim()) void create()
            }}
          >
            <label class="field">
              <span class="field-l">{t('Name')}</span>
              <input class="input" maxLength={60} placeholder={t('e.g. Acme')} value={name} onInput={(e) => set({ name: (e.target as HTMLInputElement).value })} />
            </label>
            {owned.length > 0 && (
              <label class="field">
                <span class="field-l">{t('Whose')}</span>
                <select class="select" value={group} onChange={(e) => set({ group: (e.target as HTMLSelectElement).value })}>
                  <option value="">{t('Mine')}</option>
                  {owned.map((g) => (
                    <option key={g.id} value={g.id}>
                      {t('Group {name}', { name: g.name })}
                    </option>
                  ))}
                </select>
                <span class="field-h">{t('A group’s projects go in the group’s paddocks, which its owners make.')}</span>
              </label>
            )}
            <div class="field">
              <span class="field-l">{t('Allowed hosts')}</span>
              <HostsField value={hosts} onInput={(v) => set({ hosts: v })} />
              <span class="field-h">{t('What its Home may reach besides your agents’ services: one host to a line; *.example.com for its subdomains. It can be changed later.')}</span>
            </div>
            <SaveBar dirty={d.dirty} ready={!!name.trim()} busy={busy} onDrop={d.drop} label={t('Make the paddock')} />
          </form>
        )}
      </SettingRow>
    </div>
  )
}

/** A paddock's page beside the topics, or on a phone in their place. */
export function PaddockIn({ id, onBack }: { id: string; onBack: () => void }) {
  const pd = paddockById.value.get(id)
  return (
    <>
      <div class="page-head">
        <button class="icon-btn back" onClick={onBack} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{pd?.name || t('Paddock')}</h1>
      </div>
      <p class="dim set-lead">{pd ? paddockLead(pd) : stateLoaded.value ? t('No such paddock (any more).') : ''}</p>
      {pd && (
        <div class="sb-page">
          <PaddockPageOf key={pd.id} pd={pd} />
        </div>
      )}
    </>
  )
}
