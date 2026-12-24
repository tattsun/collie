// Which MCP servers a session's sign-in card has, and whether it is open or
// folded into the plug by the composer (components/McpSignIn.tsx).
// No imports but types: scripts/mcp-check.mjs loads it on its own.
import type { Session } from './types'

/** What the user opened from the plug, until they put it aside again. */
export interface Opened {
  servers?: boolean
  connectors?: boolean
}

export interface Waiting {
  /** servers somebody set up for the agent: mine, the project's, a plugin's */
  servers: string[]
  /** connectors of my claude.ai account, by name */
  connectors: string[]
  /** the card is open (with neither, there is nothing to show) */
  open: boolean
  /** … with the connectors listed, not only counted */
  listed: boolean
}

/** A server the user hasn't put aside opens the card by itself: somebody set
 *  it up for the agent, which can't use it. A connector never does: an
 *  account has many that nobody ever connected, which is how most stay. */
export function waitingServers(s: Pick<Session, 'mcpAuth' | 'mcpConnectors'>, aside: ReadonlySet<string>, opened: Opened = {}): Waiting {
  const account = new Set(s.mcpConnectors)
  const all = s.mcpAuth || []
  const servers = all.filter((n) => !account.has(n))
  const connectors = all.filter((n) => account.has(n)).sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }))
  const listed = connectors.length > 0 && !!opened.connectors
  return { servers, connectors, listed, open: listed || (servers.length > 0 && (!!opened.servers || servers.some((n) => !aside.has(n)))) }
}

/** What the plug opens: the servers, with the connectors as one line, or
 *  only connectors, listed at once. */
export const plugOpens = (w: Waiting): Opened => (w.servers.length ? { servers: true } : { connectors: true })

/** The number on the plug: the servers that wait. Connectors get none, as
 *  nothing is wrong when they aren't connected. */
export const plugCount = (w: Waiting) => w.servers.length

/** An MCP server's name as shown: a plugin's server by the plugin's name. */
export function mcpName(name: string): string {
  const m = /^plugin:([^:]+):(.+)$/.exec(name)
  return m ? (m[1] === m[2] ? m[1] : `${m[1]} ${m[2]}`) : name
}

/** A connector's name where it says already that they are claude.ai's. */
export const connectorName = (name: string) => name.replace(/^claude\.ai (?=.)/, '')
