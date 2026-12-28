// Japanese dictionary, assembled from the per-area files in locales/ja/.
import core, { patterns } from './locales/ja/core'
import account, { patterns as accountPatterns } from './locales/ja/account'
import projects from './locales/ja/projects'
import session from './locales/ja/session'
import schedules, { patterns as schedulePatterns } from './locales/ja/schedules'
import team from './locales/ja/team'
import opsJa, { patterns as opsPatterns } from './locales/ja/ops'
import room from './locales/ja/room'
import issues, { patterns as issuePatterns } from './locales/ja/issues'
import paddocks, { patterns as paddockPatterns } from './locales/ja/paddocks'
import relnotes from './locales/ja/relnotes'
import settings from './locales/ja/settings'

export const ja: Record<string, string> = { ...account, ...projects, ...session, ...schedules, ...team, ...opsJa, ...room, ...issues, ...paddocks, ...relnotes, ...settings, ...core }
// What sessions and schedules said before Settings was the one way in to
// every setting: they keep those words, so they are read as today's.
for (const [k, v] of Object.entries({ ...session, ...schedules })) {
  ja[k.replace('Settings → Agent accounts', 'Account → Agent accounts').replace('Settings → Paddocks', 'Account → Paddocks')] ??= v
}
export const jaPatterns = [...patterns, ...schedulePatterns, ...opsPatterns, ...accountPatterns, ...issuePatterns, ...paddockPatterns]
