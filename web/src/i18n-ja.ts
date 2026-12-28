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
// What was said before Settings was the one way in to every setting: sessions,
// schedules and alerts keep the words of their day. They are read as today's.
const BEFORE = [
  ['Settings → Agent accounts', 'Account → Agent accounts'],
  ['Settings → Paddocks', 'Account → Paddocks'],
  ['Settings → Users → Homes kept after leaving a group', 'Admin → Users'],
  ['Settings → GitHub → GitHub App', 'Admin → GitHub'],
  ['Settings → Containers and storage → What takes the space', 'Admin → Storage'],
]
const asBefore = (s: string) => BEFORE.reduce((x, [now, then]) => x.replace(now, then), s)
for (const [k, v] of Object.entries(ja)) ja[asBefore(k)] ??= v
const all = [...patterns, ...schedulePatterns, ...opsPatterns, ...accountPatterns, ...issuePatterns, ...paddockPatterns]
export const jaPatterns = [...all, ...all.filter(([re]) => asBefore(re.source) !== re.source).map(([re, v]): [RegExp, string] => [new RegExp(asBefore(re.source), re.flags), v])]
