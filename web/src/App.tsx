import { t } from './i18n'
import { authed, conn, narrow, parentOf, route } from './store'
import { Sidebar, SideOpen } from './components/Sidebar'
import { NewSession } from './components/NewSession'
import { SessionView } from './components/SessionView'
import { ProjectPage, ProjectsPage } from './components/Projects'
import { Toasts } from './components/ui'
import { Viewer } from './components/Media'
import { DiagramView } from './components/DiagramView'
import { Spinner } from './components/icons'
import { cls } from './util'
import { inviteCode } from './authflow'
import { InvitePage, LoginPage, PasskeyBanner, VerifyDialog } from './components/Auth'
import { AccountPage } from './components/Account'
import { SettingsPage } from './components/Settings'
import { Jump } from './jump'
import { GroupsPage } from './components/Groups'
import { AdminPage } from './components/Admin'
import { SchedulesPage } from './components/Schedules'
import { IssuesPage } from './components/Issues'
import { IssuePage } from './components/IssueView'
import { EpicPage } from './components/Epics'
import { HelpPage } from './components/Help'
import { MorePage } from './components/More'
import { MetricsPage } from './components/Metrics'
import { TabBar, typing } from './components/TabBar'
import { GitHubReturnPage, gitHubReturn } from './components/GitHub'
import { McpReturnPage, mcpReturn } from './components/McpSignIn'
import { OpsBanner } from './components/Ops'
import { AlertBanners } from './components/Alerts'
import { BedtimeDialog } from './components/Bedtime'
import { screens } from './modules'
import { lazy, Suspense } from 'preact/compat'

// Pictures of its own: loaded when opened.
const RoomPage = lazy(() => import('./room/Room').then((m) => ({ default: m.RoomPage })))

function Main() {
  const r = route.value
  switch (r.name) {
    case 'session':
      return <SessionView key={r.id} id={r.id!} />
    case 'projects':
      return <ProjectsPage />
    case 'project':
      return <ProjectPage key={r.id} id={r.id!} />
    case 'settings':
      return <SettingsPage key={r.tab || ''} topic={r.tab} />
    case 'account':
      return <AccountPage />
    case 'groups':
      return <GroupsPage key={r.id || ''} />
    case 'admin':
      return <AdminPage />
    case 'schedules':
      return <SchedulesPage key={r.id || ''} id={r.id} />
    case 'issues':
      return <IssuesPage tab={r.tab === 'board' || r.tab === 'epics' ? r.tab : 'mine'} />
    case 'issue':
      return <IssuePage key={r.id} id={r.id!} />
    case 'epic':
      return <EpicPage key={r.id} id={r.id!} />
    case 'help':
      return <HelpPage page={r.tab || ''} section={r.query.get('s')} />
    case 'more':
      return <MorePage />
    case 'metrics':
      return <MetricsPage />
    case 'room':
      return (
        <Suspense
          fallback={
            <div class="center pad">
              <Spinner />
            </div>
          }
        >
          <RoomPage scope={r.id} />
        </Suspense>
      )
    case 'module': {
      const sc = screens.value.find((s) => s.path === r.id)
      if (sc) return <sc.view key={r.id} rest={r.tab ? r.tab.split('/') : []} query={r.query} />
      return <NewSession />
    }
    default:
      return <NewSession key={r.query.get('project') || ''} />
  }
}

/** (Of its own, as is the dot in the list: the connection's state changes
 *  whenever the page connects, and only these show it.) */
function Offline() {
  return conn.value === 'offline' ? <div class="offline">{t('Reconnecting…')}</div> : null
}

export function App() {
  if (gitHubReturn.value)
    return (
      <>
        <GitHubReturnPage />
        <Toasts />
      </>
    )
  if (mcpReturn.value)
    return (
      <>
        <McpReturnPage />
        <Toasts />
      </>
    )
  if (authed.value === null)
    return (
      <div class="login">
        <Spinner size={22} />
      </div>
    )
  if (inviteCode.value) return <InvitePage />
  if (authed.value === false) return <LoginPage />
  const r = route.value
  // at-root: a tab's first screen on a phone, which has no Back.
  return (
    <div class={cls('app', 'r-' + r.name, typing.value && 'typing', narrow.value && parentOf(r) === '' && 'at-root')}>
      <SideOpen />
      <Sidebar />
      <main class="main">
        <PasskeyBanner />
        <OpsBanner />
        <AlertBanners />
        <Main />
        <Jump />
      </main>
      <TabBar />
      <Offline />
      <Toasts />
      <Viewer />
      <DiagramView />
      <VerifyDialog />
      <BedtimeDialog />
    </div>
  )
}
