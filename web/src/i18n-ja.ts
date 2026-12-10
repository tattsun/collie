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

export const ja: Record<string, string> = { ...account, ...projects, ...session, ...schedules, ...team, ...opsJa, ...room, ...issues, ...core }
export const jaPatterns = [...patterns, ...schedulePatterns, ...opsPatterns, ...accountPatterns, ...issuePatterns]
