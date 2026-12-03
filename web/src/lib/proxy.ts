import type { Proxy } from '../types'

export const PROXY_INHERIT = ''
export const PROXY_DIRECT = 'direct'

/** The saved proxy a request's choice points at, or undefined. */
export function findProxy(choice: string, proxies: Proxy[]): Proxy | undefined {
  if (choice === PROXY_INHERIT || choice === PROXY_DIRECT) return undefined
  return proxies.find((p) => String(p.id) === choice)
}

/** True when the request is pinned to a proxy that no longer exists. */
export function isProxyMissing(choice: string, proxies: Proxy[]): boolean {
  return choice !== PROXY_INHERIT && choice !== PROXY_DIRECT && !findProxy(choice, proxies)
}

/** Label for a request's proxy choice, e.g. "Inherit (default: Burp)". */
export function proxyChoiceLabel(choice: string, proxies: Proxy[], defaultId: number | null): string {
  if (choice === PROXY_INHERIT) {
    const def = defaultId == null ? undefined : proxies.find((p) => p.id === defaultId)
    return def ? `Inherit (default: ${def.name})` : 'Inherit (no default)'
  }
  if (choice === PROXY_DIRECT) return 'Direct'
  return findProxy(choice, proxies)?.name ?? `Missing proxy #${choice}`
}

/** Short label for the URL-bar badge, or null when the request inherits. */
export function proxyBadge(choice: string, proxies: Proxy[]): { text: string; missing: boolean } | null {
  if (choice === PROXY_INHERIT) return null
  if (choice === PROXY_DIRECT) return { text: 'direct', missing: false }
  const p = findProxy(choice, proxies)
  return p ? { text: p.name, missing: false } : { text: 'missing', missing: true }
}

/** Response/history meta label for the proxy actually used: "via Burp", "direct", "via env proxy". */
export function viaLabel(used: string): string {
  if (used === 'direct') return 'direct'
  if (used === 'env') return 'via env proxy'
  if (used === 'missing') return 'missing proxy'
  return `via ${used}`
}
