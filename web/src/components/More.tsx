import { back, canSeeMetrics, desktop, me, notifyEnabled, roomOn, version } from '../store'
import { setNotify } from '../notify'
import { signOut } from '../authflow'
import { t } from '../i18n'
import { screens } from '../modules'
import { IBack, IBot, IChevron, IHelp, IPulse, ISettings, ISpark, IUsers } from './icons'
import { Toggle } from './ui'
import { ModuleRows, RoomRow } from './Sidebar'
import { hasUsage, UsagePanel } from './Usage'
import { showChecklist } from './Checklist'
import { VersionBadge } from './Updates'
import { ImageIndicator } from './Images'
import { NotesRow } from './ReleaseNotes'

// More: the phone tab bar's last tab. What the sidebar has besides the
// lists (the room, other screens, usage, the account menu, notifications,
// help) in one page.

export function MorePage() {
  const u = me.value
  const name = u?.displayName || ''
  return (
    <div class="page page-pad narrow more-page">
      <div class="page-head">
        <button class="icon-btn back" onClick={() => back()} aria-label={t('Back')}>
          <IBack size={20} />
        </button>
        <h1>{t('More')}</h1>
      </div>
      {(roomOn.value || screens.value.length > 0) && (
        <div class="more-group">
          <RoomRow />
          <ModuleRows />
        </div>
      )}
      {hasUsage() && (
        <>
          <div class="more-h">{t('Usage')}</div>
          <div class="more-group more-usage">
            <UsagePanel />
          </div>
        </>
      )}
      <div class="more-group">
        <a href="#/account" class="prow more-row">
          <span class="avatar">{(name || '?').slice(0, 1).toUpperCase()}</span>
          <span class="srow-title">{name || t('Account')}</span>
          <span class="srow-time">{t('Account')}</span>
          <IChevron size={15} />
        </a>
        <a href="#/account/agents" class="prow more-row">
          <IBot size={16} />
          <span class="srow-title">{t('Agent accounts')}</span>
          <IChevron size={15} />
        </a>
        {!desktop.value && (
          <a href="#/groups" class="prow more-row">
            <IUsers size={16} />
            <span class="srow-title">{t('Groups')}</span>
            <IChevron size={15} />
          </a>
        )}
        {canSeeMetrics.value && (
          <a href="#/metrics" class="prow more-row">
            <IPulse size={16} />
            <span class="srow-title">{t('Server metrics')}</span>
            <IChevron size={15} />
          </a>
        )}
        {u?.admin && (
          <a href="#/admin" class="prow more-row">
            <ISettings size={16} />
            <span class="srow-title">{t('Admin')}</span>
            <IChevron size={15} />
          </a>
        )}
        <div class="more-row more-toggle">
          <Toggle checked={notifyEnabled.value} onChange={(on) => void setNotify(on)} label={t('Notifications')} />
        </div>
      </div>
      <div class="more-group">
        <a href="#/help" class="prow more-row">
          <IHelp size={16} />
          <span class="srow-title">{t('Help')}</span>
          <IChevron size={15} />
        </a>
        <NotesRow class="prow more-row" />
        <button type="button" class="prow more-row" onClick={showChecklist}>
          <ISpark size={16} />
          <span class="srow-title">{t('Getting started')}</span>
          <IChevron size={15} />
        </button>
      </div>
      <div class="more-foot">
        <VersionBadge version={version.value} />
        <ImageIndicator />
        <span class="grow" />
        {!desktop.value && (
          <button type="button" class="btn ghost small danger" onClick={signOut}>
            {t('Sign out')}
          </button>
        )}
      </div>
    </div>
  )
}
