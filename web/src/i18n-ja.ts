// Japanese dictionary, assembled from the per-area files in locales/ja/.
import core, { patterns } from './locales/ja/core'
import account, { patterns as accountPatterns } from './locales/ja/account'
import projects from './locales/ja/projects'
import session from './locales/ja/session'
import schedules, { patterns as schedulePatterns } from './locales/ja/schedules'
import team from './locales/ja/team'
import opsJa, { patterns as opsPatterns } from './locales/ja/ops'
import room from './locales/ja/room'

export const ja: Record<string, string> = { ...account, ...projects, ...session, ...schedules, ...team, ...opsJa, ...room, ...core }
export const jaPatterns = [...patterns, ...schedulePatterns, ...opsPatterns, ...accountPatterns]
