import type { JSX } from 'preact'
import { IBot, IEdit, IFile, IGlobe, IList, IPlug, ISearch, ISpark, ITerminal, IBolt, IImage } from './icons'
import { rel as relTo, firstLine, home } from '../util'
import { t } from '../i18n'

const rel = (p: string | undefined, base?: string) => home(relTo(p, base))

export interface ToolView {
  icon: (p: { size?: number }) => JSX.Element
  label: string
  detail: string
  mono?: boolean
}

const s = (v: unknown) => (typeof v === 'string' ? v : '')

export function describeTool(name: string, input: any, cwd?: string): ToolView {
  const i = input && typeof input === 'object' ? input : {}
  const path = (k = 'file_path') => rel(s(i[k]) || s(i.path) || s(i.notebook_path), cwd)
  switch (name) {
    case 'Bash':
    case 'BashOutput':
      return { icon: ITerminal, label: t('Run'), detail: firstLine(s(i.command) || s(i.bash_id), 200), mono: true }
    case 'Read':
      return { icon: IFile, label: t('Read'), detail: path() + (i.offset ? `:${i.offset}` : ''), mono: true }
    case 'Write':
      return { icon: IEdit, label: t('Write'), detail: path(), mono: true }
    case 'Edit':
    case 'MultiEdit':
      return { icon: IEdit, label: t('Edit'), detail: path(), mono: true }
    case 'NotebookEdit':
      return { icon: IEdit, label: t('Edit notebook'), detail: path('notebook_path'), mono: true }
    case 'Patch': {
      const files: string[] = Array.isArray(i.files) ? i.files.map((f: string) => rel(f, cwd)) : []
      return { icon: IEdit, label: files.length > 1 ? t('Edit {n} files', { n: files.length }) : t('Edit'), detail: files.join(', '), mono: true }
    }
    case 'Grep':
      return { icon: ISearch, label: t('Search'), detail: s(i.pattern) + (i.path ? '  ' + t('in {path}', { path: rel(s(i.path), cwd) }) : ''), mono: true }
    case 'Glob':
      return { icon: ISearch, label: t('Find files'), detail: s(i.pattern), mono: true }
    case 'LS':
      return { icon: IFile, label: t('List'), detail: path('path'), mono: true }
    case 'WebFetch':
      return { icon: IGlobe, label: t('Fetch'), detail: s(i.url) }
    case 'WebSearch':
      return { icon: IGlobe, label: t('Web search'), detail: s(i.query) }
    case 'Task':
    case 'Agent':
      return { icon: IBot, label: s(i.subagent_type) || t('Agent'), detail: s(i.description) || firstLine(s(i.prompt)) }
    case 'TodoWrite':
      return { icon: IList, label: t('Update plan'), detail: '' }
    case 'Skill':
      return { icon: ISpark, label: t('Skill'), detail: s(i.skill) || s(i.name) || s(i.command) }
    case 'ViewImage':
      return { icon: IImage, label: t('View image'), detail: path('path'), mono: true }
    case 'ToolSearch':
      return { icon: ISearch, label: t('Find tools'), detail: s(i.query) }
  }
  if (name === 'mcp__collie__show_media' || name === 'mcp__collie__attach_files') {
    const files = Array.isArray(i.files) ? i.files : []
    const names = files.map((f: any) => (typeof f === 'string' ? f : s(f?.path)).split('/').pop()).filter(Boolean)
    if (name === 'mcp__collie__attach_files') return { icon: IFile, label: t('Attach files'), detail: s(i.title) || names.join(', ') }
    return { icon: IImage, label: t('Show files'), detail: s(i.title) || names.join(', ') }
  }
  if (name.startsWith('mcp__')) {
    const [, server, ...rest] = name.split('__')
    const action = rest.join('__')
    const known = MCP_ACTIONS[action]
    return { icon: known ? IGlobe : IPlug, label: known ? t(known) : `${server} · ${action.replace(/_/g, ' ')}`, detail: firstString(i) }
  }
  return { icon: IBolt, label: name, detail: firstString(i) }
}

/** What the browser tools (Playwright's MCP server) do, in words. */
const MCP_ACTIONS: Record<string, string> = {
  browser_navigate: 'Open a page in the browser',
  browser_navigate_back: 'Go back in the browser',
  browser_take_screenshot: 'Take a screenshot',
  browser_snapshot: 'Read the page',
  browser_click: 'Click in the browser',
  browser_type: 'Type in the browser',
  browser_fill_form: 'Fill in a form',
  browser_select_option: 'Choose an option in the browser',
  browser_press_key: 'Press a key in the browser',
  browser_wait_for: 'Wait for the page',
  browser_evaluate: 'Run script in the page',
  browser_close: 'Close the browser',
  browser_resize: 'Resize the browser',
  browser_tabs: 'Switch browser tabs',
}

/** What an approval's card warns of (Ask.risks), in words. */
export function riskLabel(risk: string): string {
  switch (risk) {
    case 'network':
      return t('Network')
    case 'git-push':
      return 'git push'
    case 'deletes':
      return t('Deletes')
    case 'outside':
      return t('Outside the folder')
  }
  return risk
}

/** The same told from what the page has: only for a server that doesn't say
 *  (internal/session/risks.go does, from the request before masking). */
export function riskTags(name: string, input: any, cwd?: string): string[] {
  const i = input && typeof input === 'object' ? input : {}
  const cmd = name === 'Bash' ? s(i.command) : ''
  const tags: string[] = []
  // git's own options may come before its command: git -C dir push.
  const git = (sub: string) => new RegExp(`\\bgit(\\s+(-[cC]\\s+\\S+|-\\S+))*\\s+(${sub})\\b`).test(cmd)
  const net =
    name === 'WebFetch' ||
    name === 'WebSearch' ||
    /^mcp__.*browser_navigate$/.test(name) ||
    /\b(curl|wget|ssh|scp|rsync|nc|telnet|ftp)\b|https?:\/\/|\b(npm|pnpm|yarn|bun)\s+(i|install|add|publish)\b|\bpip3?\s+install\b|\b(gem|cargo|go)\s+(install|get)\b|\b(apt|apt-get|brew|apk)\s+(install|add)\b|\bgh\s/.test(cmd) ||
    git('clone|fetch|pull|push|ls-remote')
  if (net) tags.push(t('Network'))
  if (git('push')) tags.push('git push')
  if (/(^|[\s;&|(])(rm|rmdir|unlink|shred)\s|\bgit\s+(clean|reset\s+--hard|branch\s+-D|checkout\s+--\s|restore\s)|\bgit\s+push\s+[^;&|]*(--force|\s-f\b|--delete)|\bdrop\s+(table|database|schema)\b|\btruncate\s+table\b/i.test(cmd))
    tags.push(t('Deletes'))
  if (outside(name, i, cmd, cwd)) tags.push(t('Outside the folder'))
  return tags
}

/** Whether the tool reaches beyond the session's folder (a path elsewhere, or ../ out of it). */
function outside(name: string, i: Record<string, unknown>, cmd: string, cwd?: string): boolean {
  if (!cwd) return false
  const under = (p: string) => p === cwd || p.startsWith(cwd.replace(/\/$/, '') + '/')
  const harmless = (p: string) => /^\/(tmp(\/|$)|dev\/(null|stdout|stderr|stdin)$|usr\/|bin\/|proc\/self\/)/.test(p)
  for (const k of ['file_path', 'path', 'notebook_path']) {
    const p = s(i[k])
    if (p.startsWith('/') && !under(p) && !harmless(p)) return true
    if (/(^|\/)\.\.(\/|$)/.test(p)) return true
  }
  if (name === 'Bash') {
    // Unquoted words only: quoted ones are mostly patterns ("/api/", '/a/,/b/p').
    for (const p of cmd.replace(/'[^']*'|"[^"]*"/g, ' ').split(/[\s;&|<>()=]+/)) {
      if (/^~(\/|$)/.test(p) || /^\.\.(\/|$)/.test(p) || /\/\.\.(\/|$)/.test(p)) return true
      // A path from the top of the file system, where people's and the system's files are.
      if (/^\/(home|root|etc|var|opt|srv|mnt|media|Users|boot|data|workspaces?|projects)(\/|$)/.test(p) && !under(p)) return true
    }
  }
  return false
}

function firstString(i: Record<string, unknown>): string {
  for (const k of ['command', 'description', 'query', 'url', 'path', 'file_path', 'pattern', 'prompt', 'name']) {
    if (typeof i[k] === 'string' && i[k]) return firstLine(i[k] as string)
  }
  for (const v of Object.values(i)) if (typeof v === 'string' && v) return firstLine(v)
  return ''
}
