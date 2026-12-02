// Japanese dictionary, assembled from the per-area files in locales/ja/.
import core, { patterns } from './locales/ja/core'
import account from './locales/ja/account'
import projects from './locales/ja/projects'
import session from './locales/ja/session'
import schedules, { patterns as schedulePatterns } from './locales/ja/schedules'
import team from './locales/ja/team'

export const ja: Record<string, string> = { ...account, ...projects, ...session, ...schedules, ...team, ...core }
export const jaPatterns = [...patterns, ...schedulePatterns]
