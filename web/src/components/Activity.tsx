import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import { t, ts } from '../i18n'
import { desktop, jumpTo, keepHere, keptHere, me, projectById, sessionById, toastError, users } from '../store'
import { fmtWhen, momentOf } from '../schedule'
import type { AuditEntry } from '../types'
import { Ago } from './Ago'
import { Spinner } from './icons'
import { SettingBlock, SettingFailed } from './SettingRow'
import { Segmented } from './ui'

// The audit log as people read it (internal/audit/actions.go lists the
// actions; keep the two in step).

const list = (v: unknown) => (Array.isArray(v) && v.length ? v.join(', ') : '-')

/** How a passkey came to be, for an entry about adding one. */
function viaText(e: AuditEntry) {
  const d = e.detail || {}
  switch (d.via) {
    case 'recovery':
      return d.approvedBy
        ? t('with a recovery link made by {by} and approved by {approved}', { by: d.by, approved: d.approvedBy })
        : t('with a recovery link made by {by}', { by: d.by })
    case 'server':
      return t('with a link made on the server')
    case 'device':
      return t('with a link to add a device')
    case 'invite':
      return t('with an invitation')
  }
  return ''
}

/** A project an entry is about: its name if the reader sees it, else what the entry says. */
function projectName(e: AuditEntry) {
  const id = e.target?.startsWith('project:') ? e.target.slice(8) : e.detail?.project
  return projectById.value.get(id)?.name || e.targetName || t('a project')
}

/** A session an entry is about, by title when the reader sees it (never from the log). */
function sessionName(e: AuditEntry) {
  const s = sessionById.value.get(e.target?.slice(8) || '')
  return s?.title ? `“${s.title}”` : t('a session')
}

const answers: Record<string, string> = {
  get allow() {
    return t('allowed')
  },
  get always() {
    return t('allowed for the session')
  },
  get deny() {
    return t('denied')
  },
  get answer() {
    return t('answered')
  },
}

/** What a change of the default limits of containers was: each field
 *  changed, from what to what (empty: the server's default). */
function limitChanges(d: NonNullable<AuditEntry['detail']>) {
  const v = (x: unknown) => (x ? String(x) : t('the server’s default'))
  const out: string[] = []
  for (const k of d.containerLimits as string[]) {
    const vars = { from: v(d[k + 'Was']), to: v(d[k]) }
    if (k === 'memory') out.push(t('memory {from} → {to}', vars))
    else if (k === 'cpus') out.push(t('CPUs {from} → {to}', vars))
    else if (k === 'pids') out.push(t('processes {from} → {to}', vars))
  }
  return out.join(', ')
}

/** One sentence saying what happened. */
export function describe(e: AuditEntry): string {
  const mine = e.actor && e.actor === me.value?.id
  const who = mine ? t('You') : e.actorName || (e.via === 'cli' ? t('Someone on the server') : t('Someone'))
  const user = e.user && e.user === me.value?.id ? t('you') : e.userName || t('a deleted user')
  const group = e.groupName || t('a deleted group')
  const d = e.detail || {}
  const asAdmin = d.asAdmin ? ' ' + t('(as an admin)') : ''
  switch (e.action) {
    case 'signin':
      return t('{who} signed in', { who })
    case 'signin.failed':
      return d.leftOut ? t('Failed sign-in ({what}); {n} more were left out', { what: d.what, n: d.leftOut }) : t('Failed sign-in ({what})', { what: d.what })
    case 'signout':
      return t('{who} signed out', { who })
    case 'signout.device':
      return t('{who} signed out a device ({agent})', { who, agent: d.agent || '-' })
    case 'signout.others':
      return t('{who} signed out all other devices', { who })
    case 'passkey.add': {
      const via = viaText(e)
      return via ? t('{who} added the passkey “{name}” {via}', { who, name: d.name, via }) : t('{who} added the passkey “{name}”', { who, name: d.name })
    }
    case 'passkey.remove':
      return t('{who} removed the passkey “{name}”', { who, name: d.name })
    case 'passkeys.reset':
      return t('Everyone’s passkeys were removed on the server')
    case 'link.device':
      return t('{who} made a link to add a device', { who })
    case 'recovery.request':
      return t('{who} asked for a passkey recovery link for {user}', { who, user })
    case 'recovery.approve':
      return t('{who} approved a passkey recovery link for {user}', { who, user })
    case 'recovery.decline':
      return t('{who} declined or withdrew a passkey recovery link for {user}', { who, user })
    case 'recovery.link':
      return e.via === 'cli' ? t('A passkey recovery link for {user} was made on the server', { user }) : t('{who} made a passkey recovery link for {user}', { who, user })
    case 'recovery.noticeok':
      return t('{who} confirmed a passkey added with a recovery link', { who })
    case 'invite.create':
      return d.admin ? t('{who} made an admin invitation', { who }) : t('{who} made an invitation', { who })
    case 'invite.use':
      return t('{who} joined with an invitation from {by}', { who, by: d.invitedBy || '-' })
    case 'invite.revoke':
      return d.kind === 'invite' ? t('{who} revoked an invitation', { who }) : t('{who} revoked a link for {user}', { who, user })
    case 'user.admin':
      return d.admin ? t('{who} made {user} an admin', { who, user }) : t('{who} took admin rights from {user}', { who, user })
    case 'user.disable':
      return t('{who} disabled {user}', { who, user })
    case 'user.enable':
      return t('{who} enabled {user}', { who, user })
    case 'user.delete':
      return t('{who} deleted {user}', { who, user })
    case 'user.rename':
      return t('{who} changed the display name of {user}', { who, user })
    case 'group.create':
      return t('{who} created the group {group}', { who, group })
    case 'group.delete':
      return t('{who} deleted the group {group}', { who, group }) + asAdmin
    case 'group.member':
      return (d.role === 'owner' ? t('{who} made {user} an owner of {group}', { who, user, group }) : t('{who} made {user} a member of {group}', { who, user, group })) + asAdmin
    case 'group.member.remove':
      return d.left ? t('{who} left {group}', { who, group }) : t('{who} removed {user} from {group}', { who, user, group }) + asAdmin
    case 'env.global':
      return t('{who} changed the global environment ({keys})', { who, keys: list(d.keys) })
    case 'env.personal':
      return t('{who} changed My environment ({keys})', { who, keys: list(d.keys) })
    case 'env.project':
      return t('{who} changed the secrets of {project} ({keys})', { who, project: projectName(e), keys: list(d.keys) })
    case 'settings.global':
      return d.deleted ? t('{who} deleted {path} from the global skills & MCP', { who, path: d.path }) : t('{who} changed {path} in the global skills & MCP', { who, path: d.path })
    case 'settings.personal':
      return d.deleted ? t('{who} deleted {path} from My skills & MCP', { who, path: d.path }) : t('{who} changed {path} in My skills & MCP', { who, path: d.path })
    case 'settings.instructions':
      return d.cleared ? t('{who} removed the instructions for all sessions', { who }) : t('{who} changed the instructions for all sessions', { who })
    case 'settings.bedtime':
      return d.on ? t('{who} set bedtime mode for {start}–{end}', { who, start: d.start, end: d.end }) : t('{who} turned bedtime mode off', { who })
    case 'home.rules':
      return d.widened
        ? t('{who} changed which questions Home may answer ({added} added, {changed} changed, {removed} removed)', { who, added: d.added || 0, changed: d.changed || 0, removed: d.removed || 0 })
        : t('{who} narrowed which questions Home may answer ({changed} changed, {removed} removed)', { who, changed: d.changed || 0, removed: d.removed || 0 })
    case 'question.home':
      return mine ? t('Your Home agent answered a question for you in {session}', { session: sessionName(e) }) : t('{who}’s Home agent answered a question for them in {session}', { who, session: sessionName(e) })
    case 'question.revoke':
      return t('{who} revoked Home’s answer to a question in {session} and answered again', { who, session: sessionName(e) })
    case 'settings.server':
      if ('adminGroups' in d) return d.adminGroups ? t('{who} let only admins create groups', { who }) : t('{who} let everyone create groups', { who })
      if (Array.isArray(d.containerLimits)) return t('{who} changed the default limits per container: {changes}', { who, changes: limitChanges(d) })
      return t('{who} changed the server settings', { who })
    case 'plugins.global':
      return t('{who} changed the global plugins (on: {on})', { who, on: list(d.on) })
    case 'plugins.personal':
      return t('{who} changed My plugins (on: {on})', { who, on: list(d.on) })
    case 'plugins.group':
      return t('{who} changed the plugins of {group} (on: {on})', { who, group, on: list(d.on) }) + asAdmin
    case 'plugins.project':
      return t('{who} changed the plugins of {project} (on: {on})', { who, project: projectName(e), on: list(d.on) })
    case 'account.claude':
      return d.new ? t('{who} added a Claude account ({keys})', { who, keys: list(d.keys) }) : t('{who} changed a Claude account ({keys})', { who, keys: list(d.keys) })
    case 'account.claude.rename':
      return t('{who} renamed the Claude account “{from}” to “{name}”', { who, from: d.from, name: e.targetName })
    case 'account.claude.delete':
      return t('{who} deleted a Claude account', { who })
    case 'account.claude.aws_signin':
      return d.identity ? t('{who} signed a Claude account in to AWS as {identity}', { who, identity: d.identity }) : t('{who} signed a Claude account in to AWS', { who })
    case 'account.codex.signin':
      return d.kind === 'apiKey' ? t('{who} gave Codex an OpenAI API key', { who }) : t('{who} signed in to Codex', { who })
    case 'account.codex.signout':
      return t('{who} signed Codex out', { who })
    case 'account.antigravity.signin':
      return d.kind === 'apiKey' ? t('{who} gave Antigravity a Gemini API key', { who }) : t('{who} signed in to Antigravity with Google', { who })
    case 'account.antigravity.signout':
      return t('{who} signed Antigravity out', { who })
    case 'account.opencode.key':
      return t('{who} gave OpenCode an API key for {provider}', { who, provider: d.provider })
    case 'account.opencode.remove':
      return t('{who} removed {provider} from OpenCode', { who, provider: d.provider })
    case 'account.github':
      return t('{who} connected GitHub ({login})', { who, login: d.login })
    case 'account.github.disconnect':
      return t('{who} disconnected GitHub', { who })
    case 'account.github.author':
      return t('{who} changed the name or email of commits for a GitHub connection ({login})', { who, login: d.login })
    case 'github.app':
      return d.created ? t('{who} created Collie’s GitHub App', { who }) : t('{who} removed Collie’s GitHub App', { who })
    case 'image.put':
      return d.new ? t('{who} added the agent image {name}', { who, name: e.targetName }) : t('{who} changed the agent image {name}', { who, name: e.targetName })
    case 'image.delete':
      return t('{who} deleted an agent image', { who })
    case 'image.default':
      return t('{who} changed the default agent image', { who })
    case 'image.build':
      return t('{who} rebuilt an agent image', { who })
    case 'project.create':
      return d.runtime === 'host' ? t('{who} created {project}, running on the server', { who, project: projectName(e) }) : t('{who} created {project}', { who, project: projectName(e) })
    case 'project.delete':
      return t('{who} deleted {project}', { who, project: projectName(e) })
    case 'project.runtime':
      return d.runtime === 'host' ? t('{who} made {project} run on the server', { who, project: projectName(e) }) : t('{who} made {project} run in containers', { who, project: projectName(e) })
    case 'project.network':
      return d.mode === 'allowlist'
        ? t('{who} limited where {project} can connect ({hosts})', { who, project: projectName(e), hosts: list(d.hosts) })
        : t('{who} let {project} reach the internet', { who, project: projectName(e) })
    case 'project.settings':
      return t('{who} changed the settings of {project} ({what})', { who, project: projectName(e), what: list(d.changed) })
    case 'paddock.create': {
      const internet = d.homeNet === 'internet'
      return (
        t('{who} made the paddock {name}', { who, name: d.name || e.targetName }) +
        (internet ? ' ' + t('(its Homes on the whole internet)') : '') +
        (d.hosts?.length
          ? ' ' + (internet ? t('(hosts for its new projects: {hosts})', { hosts: list(d.hosts) }) : t('(its Home may reach {hosts})', { hosts: list(d.hosts) }))
          : '') +
        (d.githubFitOnly ? ' ' + t('(GitHub: only connections that reach just its repositories)') : '') +
        bringNotes(d, ['allowOwn', 'allowConnectors', 'groupPlugins'].filter((k) => k in d))
      )
    }
    case 'paddock.change': {
      // What changed, the network first; entries from before "changed"
      // was written say it by what they hold.
      const changed: string[] = d.changed || [...(d.hosts ? ['netAllow'] : []), ...(d.name ? ['name'] : [])]
      const hosts = list(d.hosts)
      let line: string
      let rest = changed
      if (d.homeNet) {
        line = d.homeNet === 'internet'
          ? t('{who} put the Homes of {name} on the whole internet', { who, name: e.targetName })
          : t('{who} put the Homes of {name} back on its allowlist', { who, name: e.targetName })
        rest = changed.filter((c) => c !== 'homeNet')
      } else if (changed.includes('netAllow')) {
        line = t('{who} changed which hosts the Home of {name} may reach ({hosts})', { who, name: e.targetName, hosts })
        rest = changed.filter((c) => c !== 'netAllow')
      } else if (changed.includes('githubFitOnly')) {
        line = d.githubFitOnly
          ? t('{who} limited {name} to GitHub connections that reach just its repositories', { who, name: e.targetName })
          : t('{who} let every member’s GitHub connection be used in {name}', { who, name: e.targetName })
        rest = changed.filter((c) => c !== 'githubFitOnly')
      } else if (changed.some((c) => bringFields.includes(c))) {
        line = t('{who} changed what may come into {name}', { who, name: e.targetName })
      } else {
        return t('{who} renamed a paddock to {name}', { who, name: d.name || e.targetName })
      }
      return (
        line +
        (rest.includes('netAllow') ? ' ' + t('(its hosts now {hosts})', { hosts }) : '') +
        (rest.includes('githubFitOnly') ? ' ' + (d.githubFitOnly ? t('(GitHub: only connections that reach just its repositories)') : t('(GitHub: every member’s connection)')) : '') +
        (rest.includes('name') && d.name ? ' ' + t('(renamed to {name})', { name: d.name }) : '') +
        bringNotes(d, rest) +
        (d.membersOff ? ' ' + t('(turned off for {n} member(s))', { n: d.membersOff }) : '')
      )
    }
    case 'paddock.delete':
      return t('{who} deleted the paddock {name} and its Homes', { who, name: d.name || e.targetName })
    case 'paddock.move':
      return t('{who} moved {project} from {from} to {to}', {
        who,
        project: projectName(e),
        from: d.from ? d.fromName || t('a paddock') : t('the default paddock'),
        to: d.to ? d.toName || t('a paddock') : t('the default paddock'),
      }) +
        (d.deleted ? ' ' + t('({n} Home conversation(s) deleted)', { n: d.deleted }) : '') +
        (d.archived ? ' ' + t('({n} Home conversation(s) archived)', { n: d.archived }) : '') +
        (d.githubChoicesDropped ? ' ' + t('({n} GitHub choice(s) for it dropped)', { n: d.githubChoicesDropped }) : '') +
        (d.homesRenewed ? ' ' + t('({n} container home(s) made anew)', { n: d.homesRenewed }) : '') +
        (d.githubOwnersLeftOut?.length ? ' ' + t('(not noted, added after the preview: {owners})', { owners: list(d.githubOwnersLeftOut) }) : '')
    case 'paddock.github':
      return d.conn
        ? t('{who} chose a GitHub connection for {name} (@{login})', { who, name: e.targetName || t('a paddock'), login: d.login || '?' }) + fitMark(d.state)
        : t('{who} chose no GitHub connection for {name}', { who, name: e.targetName || t('a paddock') })
    case 'project.github':
      return d.conn === 'none'
        ? t('{who} chose no GitHub for {project}', { who, project: projectName(e) })
        : d.conn
          ? t('{who} chose a GitHub connection for {project} (@{login})', { who, project: projectName(e), login: d.login || '?' }) + fitMark(d.state)
          : t('{who} let {project} use the paddock’s GitHub connection', { who, project: projectName(e) })
    case 'paddock.owners':
      return (
        t('{who} had Collie note the repository owners of {name} again ({owners})', { who, name: e.targetName || t('a paddock'), owners: list(d.owners) }) +
        (d.leftOut?.length ? ' ' + t('(not noted, added after the preview: {owners})', { owners: list(d.leftOut) }) : '')
      )
    case 'paddock.secrets': {
      const what = [
        d.added?.length ? t('added {keys}', { keys: list(d.added) }) : '',
        d.changed?.length ? t('replaced {keys}', { keys: list(d.changed) }) : '',
        d.removed?.length ? t('removed {keys}', { keys: list(d.removed) }) : '',
      ].filter(Boolean)
      return t('{who} changed the secrets of {name} ({what})', { who, name: e.targetName || t('a paddock'), what: what.join('; ') })
    }
    case 'paddock.bring': {
      const on = [...(d.mcp || []), ...(d.plugins || [])]
      const off = [...(d.mcpOff || []), ...(d.pluginsOff || [])]
      const what = [on.length ? t('on: {list}', { list: list(on) }) : t('none of their MCP servers and plugins'), off.length ? t('off: {list}', { list: list(off) }) : '', d.connectors ? t('connectors on') : t('connectors off')]
      return t('{who} changed what of theirs comes into {name} ({what})', { who, name: e.targetName || t('a paddock'), what: what.filter(Boolean).join('; ') })
    }
    case 'paddock.plugins': {
      const name = e.targetName || t('a paddock')
      const items = list(((d.updated || d.dropped || []) as string[]).map((id, i) => `${id} (${(d.commits || [])[i] || '-'})`))
      if (d.dropped)
        return d.scope === 'own'
          ? t('Collie took {items} out of what {user} brings into {name}: its marketplace no longer lists it', { items, user, name })
          : t('Collie took {items} out of the group’s plugins of {name}: its marketplace no longer lists it', { items, name })
      return d.scope === 'own'
        ? t('{who} took in the update of their own {items} for {name}', { who, items, name })
        : t('{who} took in the update of the group’s {items} for {name}', { who, items, name })
    }
    case 'paddock.claude':
      return d.account
        ? t('{who} chose their Claude account “{account}” for {name}', { who, account: d.accountName || '?', name: e.targetName || t('a paddock') })
        : t('{who} went back to their default Claude account for {name}', { who, name: e.targetName || t('a paddock') })
    case 'paddock.env':
      return d.copied?.length
        ? t('{who} copied {copied} into their variables for {name}, from {from}', {
            who,
            copied: list(d.copied),
            name: e.targetName || t('a paddock'),
            from: d.from ? d.fromName || t('a paddock') : t('My environment'),
          })
        : t('{who} changed their variables for {name} ({keys})', { who, name: e.targetName || t('a paddock'), keys: list(d.keys) })
    case 'home.held':
      return d.for
        ? t('{who} gave {user} back an earlier Home in {name}, and Collie kept the one they had there for the admins', {
            who,
            user,
            name: e.targetName || t('a paddock'),
          })
        : t('Collie kept {user}’s Home in {name} for the admins: they left {group}', { user, name: e.targetName || t('a paddock'), group })
    case 'home.export':
      return t('{who} downloaded {user}’s Home in {name}', { who, user, name: e.targetName || t('a paddock') })
    case 'home.restore':
      return d.replaced
        ? t('{who} gave {user} back their Home in {name}, and kept the one they had there in its place', { who, user, name: e.targetName || t('a paddock') })
        : t('{who} gave {user} back their Home in {name}', { who, user, name: e.targetName || t('a paddock') })
    case 'home.delete':
      return t('{who} deleted {user}’s Home in {name}, kept since they left a group', { who, user, name: e.targetName || t('a paddock') })
    case 'session.delete':
      return t('{who} deleted {session}', { who, session: sessionName(e) })
    case 'session.archive':
      return d.archived ? t('{who} archived {session}', { who, session: sessionName(e) }) : t('{who} unarchived {session}', { who, session: sessionName(e) })
    case 'session.worktree_remove':
      return t('{who} removed the worktree of {session}', { who, session: sessionName(e) })
    case 'session.worktree_restore':
      return d.branchMade ? t('{who} made the worktree and branch of {session} again', { who, session: sessionName(e) }) : t('{who} made the worktree of {session} again', { who, session: sessionName(e) })
    case 'session.mode':
      return t('{who} switched {session} to the mode {mode}', { who, session: sessionName(e), mode: d.mode })
    case 'session.model':
      return t('{who} switched {session} to the model {model}', { who, session: sessionName(e), model: d.model || '-' })
    case 'session.effort':
      return d.effort ? t('{who} switched {session} to the effort {effort}', { who, session: sessionName(e), effort: d.effort }) : t('{who} switched {session} to its model’s own effort', { who, session: sessionName(e) })
    case 'comment.delete': {
      const author = users.value.find((u) => u.id === d.author)
      return t('{who} deleted a comment by {author} in {session}', { who, author: d.author === me.value?.id ? t('you') : author?.displayName || author?.name || t('a deleted user'), session: sessionName(e) })
    }
    case 'session.share':
      return d.shared ? t('{who} shared {session} with the group', { who, session: sessionName(e) }) : t('{who} made {session} private', { who, session: sessionName(e) })
    case 'approval':
      return t('{who} {answer} {tool} in {session}', { who, answer: answers[d.answer] || d.answer, tool: d.tool || t('a question'), session: sessionName(e) })
    case 'container.stop':
      return d.kill ? t('{who} killed the containers of {project}', { who, project: projectName(e) }) : t('{who} stopped {project}', { who, project: projectName(e) })
    case 'container.kill':
      return t('{who} killed a container of {user}', { who, user })
    case 'schedule.create':
      if (d.once) return t('{who} scheduled a single run ({when}, mode {mode})', { who, when: fmtWhen(momentOf(d.once, d.tz), d.tz), mode: d.mode || '-' })
      return t('{who} created a schedule ({cron}, mode {mode})', { who, cron: d.cron, mode: d.mode || '-' })
    case 'schedule.change':
      return t('{who} changed a schedule ({what})', { who, what: list(d.changed) })
    case 'schedule.delete':
      return t('{who} deleted a schedule', { who })
    case 'issue.delete':
      return t('{who} deleted the issue {key} “{title}”', { who, key: d.key || '-', title: d.title || '' })
    case 'issue.done':
      return d.why === 'commit'
        ? t('Collie marked {key} Done: commit {hash} by {author} on the default branch closes it', { key: d.key || '-', hash: String(d.commit || '').slice(0, 7), author: d.author || '?' })
        : t('{who} marked {key} Done, confirming their Home’s proposal', { who, key: d.key || '-' })
    case 'epic.delete':
      return t('{who} deleted the epic “{name}”', { who, name: d.name || '' })
    case 'update.started':
      return e.actor ? t('{who} started the update to {to}', { who, to: d.to }) : t('Collie started updating itself to {to}', { to: d.to })
    case 'update.scheduled':
      return t('Collie scheduled a restart for the update to {to}', { to: d.version || '-' })
    case 'update.done':
      return t('Collie updated from {from} to {to}', { from: d.from, to: d.to })
    case 'update.failed':
    case 'update.rolled_back':
      return t('The update to {to} failed; Collie went back to {from}', { from: d.from || '-', to: d.to || '-' })
    case 'user.transferred':
      return t('{who} moved the projects and schedules of {user} to someone else', { who, user })
    case 'settings.changed':
      return t('{who} changed the server settings', { who })
    case 'audit.leftout':
      return t('{n} more entries were left out to keep the log from being flooded', { n: d.leftOut })
    case 'update.settings':
      return d.auto ? t('{who} turned automatic updates on', { who }) : t('{who} turned automatic updates off', { who })
    case 'firewall':
      switch (d.state) {
        case 'ok':
          return t('Firewall check: agents are kept off your network')
        case 'exposed':
          return d.blocking ? t('Firewall check: agents could get through; isolated projects stopped starting') : t('Firewall check: agents could get through')
        case 'unverified':
          return t('Firewall check: the firewall couldn’t be confirmed')
      }
      return t('Firewall check failed')
  }
  // Collie's own reports (package ops) say what happened in English.
  if (d.text) return e.actor ? `${who}: ${d.text}` : d.text
  return `${who}: ${e.action}`
}

/** ✓ or ⚠ after a GitHub connection chosen in a paddock: how it fit. */
const fitMark = (state: unknown) => (state === 'ok' ? ' ✓' : state === 'warn' ? ' ⚠' : '')

/** A paddock's settings of what members may bring in. */
const bringFields = ['allowOwn', 'allowConnectors', 'groupPlugins']

/** What a paddock's entry says of what members may bring in, for the
 *  fields in changed. */
function bringNotes(d: NonNullable<AuditEntry['detail']>, changed: string[]) {
  const out: string[] = []
  if (changed.includes('allowOwn')) out.push(d.allowOwn ? t('(members may bring their own MCP servers and plugins)') : t('(members’ own MCP servers and plugins no longer)'))
  if (changed.includes('allowConnectors')) out.push(d.allowConnectors ? t('(claude.ai connectors allowed)') : t('(claude.ai connectors no longer)'))
  if (changed.includes('groupPlugins')) out.push(t('(the group’s plugins: {list})', { list: list(d.groupPlugins) }))
  return out.map((x) => ' ' + x).join('')
}

/** Where it came from: the device and address, or Home. */
export function whereFrom(e: AuditEntry) {
  if (e.via === 'home') return t('by Home')
  if (e.via === 'cli') return t('on the server')
  return [e.agent, e.ip].filter(Boolean).join(' · ')
}

export function EntryRow({ e }: { e: AuditEntry }) {
  const from = whereFrom(e)
  return (
    <div class="sr sr-entry">
      <span>{describe(e)}</span>
      <span class="sr-sub">
        <Ago at={e.t} />
        {from && <span class="mono">{' · ' + from}</span>}
      </span>
    </div>
  )
}

/** My changes of the last 7 days that keep working after a device is signed out. */
export const askRecentChanges = () => api<{ entries: AuditEntry[] }>('GET', '/api/me/audit?recent=1&limit=50').then((r) => r.entries)

/** How many of them are shown at first: what is under them stays near. */
const FEW = 5

export function RecentChanges({ list }: { list: AuditEntry[] }) {
  const [all, setAll] = useState(false)
  const shown = all ? list : list.slice(0, FEW)
  return (
    <SettingBlock
      at="recent-changes"
      title={t('Recent changes to your account')}
      lead={t('Changes from the last 7 days that keep working after a device is signed out. If you see one you didn’t make, undo it, and sign out the device it came from.')}
    >
      {!list.length && <p class="sr sr-none dim small">{t('No changes in the last 7 days.')}</p>}
      {shown.map((e, i) => (
        <EntryRow key={i} e={e} />
      ))}
      {shown.length < list.length && (
        <div class="sr">
          <button type="button" class="sr-btn sr-all" onClick={() => setAll(true)}>
            {t('Show all {n}', { n: list.length })}
          </button>
        </div>
      )}
    </SettingBlock>
  )
}

/** What the type filter offers: a label and the actions (or prefixes) it means. */
function kinds(admin: boolean): [string, string][] {
  const all: [string, string, boolean][] = [
    [t('Sign-ins'), 'signin,signin.failed,signout,signout.', true],
    [t('Passkeys and links'), 'passkey.,passkeys.,link.,recovery.,invite.', true],
    [t('Users'), 'user.', true],
    [t('Groups'), 'group.,plugins.group', true],
    [t('Settings and environments'), 'env.,settings.,plugins.,account.,github.', true],
    [t('Projects'), 'project.', false],
    [t('Sessions and approvals'), 'session.,approval', false],
    [t('Containers and images'), 'container.,image.', true],
    [t('Schedules'), 'schedule.', false],
    [t('Issues'), 'issue.,epic.', false],
    [t('Updates'), 'update.', true],
    [t('The server’s health'), 'disk.,state.,auth.restored,collie.,health.,storage.', true],
    [t('Firewall check'), 'firewall', true],
  ]
  return all.filter(([, , forAdmin]) => !admin || forAdmin).map(([l, v]) => [l, v])
}

/** Settings → Activity: what I did, and for admins what everyone's sign-ins
 *  and changes of the server were. An address (?at=) opens one of the two,
 *  and coming back to the page the one it was left at. */
export function ActivityTopic() {
  const both = !!me.value?.admin && !desktop.value
  const marks = jumpTo.value
  const [everyone, setEveryone] = useState(() => !!(keptHere() as { everyone?: boolean } | undefined)?.everyone)
  const show = (v: boolean) => {
    setEveryone(v)
    keepHere({ everyone: v })
  }
  useLayoutEffect(() => {
    if (marks?.includes('activity')) show(true)
    else if (marks?.includes('my-activity')) show(false)
  }, [marks])
  const all = both && everyone
  return (
    <div class="sb-page" data-at={all ? 'activity' : 'my-activity'}>
      {both && (
        <Segmented<'me' | 'everyone'>
          label={t('Whose activity')}
          value={everyone ? 'everyone' : 'me'}
          onChange={(v) => show(v === 'everyone')}
          options={[
            { value: 'me', label: t('You') },
            { value: 'everyone', label: t('Everyone') },
          ]}
        />
      )}
      {all ? (
        <SettingBlock title={t('Everyone’s activity')} lead={t('Sign-ins, users, groups and server settings, for everyone. People’s own projects, sessions and settings aren’t shown here: each person sees theirs on this page.')}>
          <Entries key="everyone" admin />
        </SettingBlock>
      ) : (
        <SettingBlock title={t('Your activity')} lead={t('What you did, and what admins did to your account. Names of keys and files are kept, never their values or what was said in a session.')}>
          <Entries key="me" />
        </SettingBlock>
      )}
    </div>
  )
}

/** The audit log: everyone's server, user and group events (admin), or the user's own. */
function Entries({ admin }: { admin?: boolean }) {
  const [type, setType] = useState('')
  const [who, setWho] = useState('')
  const [entries, setEntries] = useState<AuditEntry[] | null>(null)
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState('')
  const asked = useRef(0)
  const load = async (before = 0) => {
    // (What an earlier choice of the filters finds comes too late.)
    const mine = ++asked.current
    setBusy(true)
    setFailed('')
    const q = new URLSearchParams({ limit: '100' })
    if (type) q.set('type', type)
    if (admin && who) q.set('user', who)
    if (before) q.set('before', String(before))
    try {
      const r = await api<{ entries: AuditEntry[]; more: boolean }>('GET', `/api/${admin ? 'admin' : 'me'}/audit?${q}`)
      if (mine !== asked.current) return
      setEntries((prev) => (before && prev ? [...prev, ...r.entries] : r.entries))
      setMore(r.more)
    } catch (e) {
      if (mine !== asked.current) return
      // (What is there is of other filters: only older ones are missing.)
      if (before) return toastError(e)
      setEntries(null)
      setMore(false)
      setFailed(ts(String((e as Error).message || e)))
    } finally {
      if (mine === asked.current) setBusy(false)
    }
  }
  useEffect(() => void load(), [type, who])
  return (
    <>
      <div class="sr sr-filters">
        <select class="select" value={type} onChange={(e) => setType((e.target as HTMLSelectElement).value)} aria-label={t('Type')}>
          <option value="">{t('Everything')}</option>
          {kinds(!!admin).map(([label, v]) => (
            <option key={v} value={v}>
              {label}
            </option>
          ))}
        </select>
        {admin && (
          <select class="select" value={who} onChange={(e) => setWho((e.target as HTMLSelectElement).value)} aria-label={t('User')}>
            <option value="">{t('Everyone')}</option>
            {users.value.map((u) => (
              <option key={u.id} value={u.id}>
                {u.displayName} ({u.name})
              </option>
            ))}
          </select>
        )}
      </div>
      {!entries && <div class="sr sr-wait">{failed ? <SettingFailed onRetry={() => void load()}>{failed}</SettingFailed> : <Spinner />}</div>}
      {entries?.length === 0 && <p class="sr sr-none dim small">{t('Nothing recorded yet.')}</p>}
      {entries?.map((e, i) => (
        <EntryRow key={i} e={e} />
      ))}
      {more && entries && (
        <div class="sr">
          <button type="button" class="sr-btn sr-all" disabled={busy} onClick={() => void load(entries[entries.length - 1].t)}>
            {busy && <Spinner size={12} />} {t('Older')}
          </button>
        </div>
      )}
    </>
  )
}
