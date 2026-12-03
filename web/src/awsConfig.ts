// AWS settings of Bedrock accounts: reading them from a pasted
// ~/.aws/config, and what Claude Code does with them. Kept apart from the UI
// so scripts/aws-config-check.mjs can run it with Node.

/** Where a Bedrock account signs in with AWS IAM Identity Center. */
export interface SSOFields {
  startUrl: string
  region: string
  accountId: string
  roleName: string
}

/** A Bedrock account that signs in with console credentials (as aws login does), then assumes a role. */
export interface LoginFields {
  signInRegion: string
  roleArn: string
  externalId: string
  sessionName: string
}

/** The sections of a pasted ~/.aws/config, by name ("profile x", "sso-session y", "default"), in order. */
function parseINI(text: string) {
  const sections: Record<string, Record<string, string>> = {}
  const order: string[] = []
  let cur: Record<string, string> | null = null
  for (const raw of text.split(/\r?\n/)) {
    // Comments: whole lines, or after a space (a start URL may end in "#").
    const l = raw.replace(/\s[#;].*$/, '').trim()
    if (!l || l.startsWith('#') || l.startsWith(';')) continue
    const h = /^\[\s*(.+?)\s*\]$/.exec(l)
    if (h) {
      const name = h[1].replace(/\s+/g, ' ')
      cur = sections[name] ??= {}
      order.push(name)
      continue
    }
    const kv = /^([A-Za-z0-9_.-]+)\s*=\s*(.*)$/.exec(l)
    if (!kv) continue
    if (!cur) {
      cur = sections.default ??= {}
      order.push('default')
    }
    cur[kv[1].toLowerCase()] = kv[2].trim()
  }
  return { sections, order }
}

/**
 * Reads SSO settings from a pasted ~/.aws/config: the first profile with an
 * account (and the [sso-session] it names), or just an [sso-session] block.
 */
export function parseAWSConfig(text: string): Partial<SSOFields> & { awsRegion?: string } {
  const { sections, order } = parseINI(text)
  const isSession = (n: string) => n.startsWith('sso-session ')
  const profiles = order.filter((n) => !isSession(n))
  const pname = profiles.find((n) => sections[n].sso_account_id) ?? profiles[0]
  const p = (pname && sections[pname]) || {}
  const sess = (p.sso_session && sections['sso-session ' + p.sso_session]) || sections[order.find(isSession) || ''] || {}
  const out: Partial<SSOFields> & { awsRegion?: string } = {}
  const put = (k: keyof typeof out, v?: string) => v && (out[k] = v)
  put('startUrl', sess.sso_start_url || p.sso_start_url)
  put('region', sess.sso_region || p.sso_region)
  put('accountId', p.sso_account_id)
  put('roleName', p.sso_role_name)
  put('awsRegion', p.region)
  return out
}

/**
 * Reads a role on top of aws login from a pasted ~/.aws/config: the first
 * profile with role_arn whose credentials come from an aws login sign-in,
 * else the first with role_arn. The way to the profile with login_session
 * may go through other profiles, by source_profile or by a credential_process
 * that runs aws configure export-credentials --profile X. mfa: the role
 * profile asks for an MFA code, which Collie can't give.
 */
export function parseAWSLoginConfig(text: string): Partial<LoginFields> & { awsRegion?: string; mfa?: boolean } {
  const { sections, order } = parseINI(text)
  const profile = (name?: string) => (name ? sections['profile ' + name] || (name === 'default' ? sections.default : undefined) : undefined)
  // The aws login profile a profile's credentials come from. Not through
  // another role: Collie assumes one role with the sign-in's credentials.
  const signIn = (name: string | undefined, seen = new Set<string>()): Record<string, string> | undefined => {
    const p = profile(name)
    if (!name || !p || seen.has(name)) return undefined
    seen.add(name)
    if (p.login_session) return p
    if (p.role_arn) return undefined
    return signIn(p.source_profile || exportedProfile(p.credential_process), seen)
  }
  const roles = order.filter((n) => !n.startsWith('sso-session ') && sections[n].role_arn)
  const rname = roles.find((n) => signIn(sections[n].source_profile)) ?? roles[0]
  const r = (rname && sections[rname]) || {}
  const src = signIn(r.source_profile) || sections[order.find((n) => sections[n].login_session) || ''] || {}
  const out: Partial<LoginFields> & { awsRegion?: string; mfa?: boolean } = {}
  const put = (k: Exclude<keyof typeof out, 'mfa'>, v?: string) => v && (out[k] = v)
  put('roleArn', r.role_arn)
  put('externalId', r.external_id)
  put('sessionName', r.role_session_name)
  put('signInRegion', src.region)
  put('awsRegion', r.region || src.region)
  if (r.mfa_serial) out.mfa = true
  return out
}

/** The profile a credential_process of aws configure export-credentials reads, if it names one. */
function exportedProfile(cmd?: string) {
  if (!cmd || !/\bconfigure\s+export-credentials\b/.test(cmd)) return undefined
  return /(?:^|\s)--profile(?:\s+|=)(["']?)([^\s"']+)\1/.exec(cmd)?.[2]
}

/**
 * The cross-region inference profile prefix Claude Code derives from the AWS
 * region it calls Bedrock in, when ANTHROPIC_BEDROCK_REGION_PREFIX is unset.
 */
export const regionPrefix = (region: string) =>
  region.startsWith('us-gov-') ? 'us-gov' : region.startsWith('us-') ? 'us' : region.startsWith('eu-') ? 'eu' : region.startsWith('ap-') ? 'apac' : 'global'

/** The inference profile a Bedrock AccessDenied names (as Claude Code reports it), e.g. us.anthropic.claude-opus-5-5. */
export const deniedProfile = (text: string) =>
  /not authorized to perform: bedrock:\w+ on resource: arn:aws[\w-]*:bedrock:[\w-]*:\d*:inference-profile\/([\w.:-]+)/.exec(text)?.[1]
