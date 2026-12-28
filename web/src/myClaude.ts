// My Claude accounts and what my agents run on, for Settings and the pages
// that let me choose one: mine only, whoever was signed in here before.
import { computed, signal } from '@preact/signals'
import { api } from './api'
import type { LoginFields, SSOFields } from './awsConfig'
import type { Choices } from './claudeAccount'
import { same } from './settingsDrafts'
import { me } from './store'

export type Kind = 'subscription' | 'bedrock' | 'apikey' | 'custom'

/** A Bedrock account's AWS sign-in settings and sign-in (never a token). */
export interface SSOView extends SSOFields, Partial<LoginFields> {
  method?: 'sso' | 'login'
  status: 'signed-in' | 'signed-out' | 'ended'
  signedInAt?: number
  endedAt?: number
  /** When the sign-in is expected to end, from how long the previous one lasted (none on a first sign-in). */
  endsAt?: number
  /** Who signed in (console sign-ins): an IAM user's or role session's ARN. */
  identity?: string
  /** What AWS said when it last refused the role ("Code: message"), and the role session name Collie sent then. */
  roleError?: string
  roleSession?: string
}

export interface ClaudeAccount {
  id: string
  name: string
  kind: Kind
  values?: Record<string, string>
  secrets?: Record<string, boolean>
  raw?: string
  sso?: SSOView
  /** A subscription's: when its token was saved. */
  signedInAt?: number
}
export type ClaudeAccounts = Choices<ClaudeAccount>

/** What my Claude agents run on somewhere (sandbox/claudeused.go). */
export interface ClaudeUse {
  /** The account chosen, or where the key is that is used instead ("" for neither). */
  from: '' | 'account' | 'server' | 'mine' | 'my-variables' | 'paddock' | 'project' | 'settings' | 'login' | 'host'
  /** The account chosen, whether or not it is used. */
  account?: string
  /** The one chosen was deleted: Claude Code waits for another choice. */
  lost?: boolean
}
export interface ClaudeUsed {
  default: ClaudeUse
  projects: Record<string, ClaudeUse>
  paddocks: Record<string, ClaudeUse>
}

const asked = signal<{ uid: string; d: ClaudeAccounts } | null>(null)
/** My accounts, as the server last told them. */
export const myClaude = computed(() => (asked.value && asked.value.uid === me.value?.id ? asked.value.d : null))
export async function askMyClaude(): Promise<ClaudeAccounts> {
  const uid = me.value?.id || ''
  const d = await api<ClaudeAccounts>('GET', '/api/me/claude/accounts')
  // (The same as before: nothing that goes by them is asked for again.)
  if (asked.peek()?.uid !== uid || !same(asked.peek()?.d, d)) asked.value = { uid, d }
  return d
}
/** (It asks nobody outside of Collie.) */
export const askClaudeUsed = () => api<ClaudeUsed>('GET', '/api/me/claude/used')
