import type { Auth, KV, Proxy, RequestSpec, SNAPMode } from '../types'
import { parseQuery } from './url'

export function newSpec(): RequestSpec {
  return {
    method: 'GET',
    url: '',
    params: [],
    headers: [],
    auth: { type: 'none' },
    body: { mode: 'none' },
    options: { timeoutMs: 30000, followRedirects: true, verifySSL: true, proxy: '' },
    extractions: [],
  }
}

/** Normalize SNAP auth fields, filling default mode and timestampOffset. */
export function normalizeSnapAuth(auth: Partial<Auth>): Auth {
  const trimmedMode = (auth.mode ?? '').trim()
  const rawMode = trimmedMode.includes('{{') ? trimmedMode : trimmedMode.toLowerCase()
  const rawOffset = (auth.timestampOffset ?? '').trim()
  return {
    ...auth,
    type: 'snap',
    mode: (rawMode || 'symmetric') as SNAPMode,
    timestampOffset: rawOffset || '+07:00',
  }
}

/** Fill in missing fields and re-derive enabled params from the URL. */
export function normalizeSpec(s: Partial<RequestSpec> | null | undefined): RequestSpec {
  const d = newSpec()
  let auth: Auth = { ...d.auth, ...s?.auth }
  if (!auth.type) {
    auth.type = 'none'
  }
  if (auth.type === 'snap') {
    auth = normalizeSnapAuth(auth)
  }
  const spec: RequestSpec = {
    ...d,
    ...s,
    method: (s?.method || 'GET').toUpperCase(),
    url: s?.url ?? '',
    params: s?.params ?? [],
    headers: s?.headers ?? [],
    auth,
    body: { ...d.body, ...s?.body },
    options: {
      ...d.options,
      ...s?.options,
      proxy: typeof s?.options?.proxy === 'string' ? s.options.proxy : '',
    },
    extractions: s?.extractions ?? [],
  }
  spec.params = syncParamsFromUrl(spec.url, spec.params)
  return spec
}

/** Format the effective proxy label returned by execute/history for display. */
export function formatProxyMeta(proxy?: string): string {
  if (!proxy) return ''
  if (proxy === 'direct' || proxy === 'env') return proxy
  return `via ${proxy}`
}

export type RequestProxyInfo = {
  kind: 'inherit' | 'direct' | 'proxy' | 'loading' | 'missing'
  label: string
}

/** Label for the per-request "Inherit" option, reflecting the active global default. */
export function inheritProxyLabel(
  proxies: Pick<Proxy, 'id' | 'name'>[],
  defaultProxyId: number | null | undefined,
): string {
  if (defaultProxyId != null) {
    const def = proxies.find((p) => p.id === defaultProxyId)
    if (def) return `Inherit (default: ${def.name})`
  }
  return 'Inherit (env)'
}

/** Resolve the per-request proxy option into a UI display descriptor. */
export function describeRequestProxy(
  proxyOption: string,
  proxies: Pick<Proxy, 'id' | 'name'>[],
  defaultProxyId: number | null | undefined = null,
  proxiesLoaded = true,
): RequestProxyInfo {
  if (!proxyOption) return { kind: 'inherit', label: inheritProxyLabel(proxies, defaultProxyId) }
  if (proxyOption === 'direct') return { kind: 'direct', label: 'Direct' }
  const found = proxies.find((p) => String(p.id) === proxyOption)
  if (found) return { kind: 'proxy', label: found.name }
  if (!proxiesLoaded) return { kind: 'loading', label: `Proxy #${proxyOption}` }
  return { kind: 'missing', label: `Missing (#${proxyOption})` }
}

/** Enabled params come from the URL; disabled ones are kept from the old list. */
export function syncParamsFromUrl(url: string, old: KV[]): KV[] {
  return [...parseQuery(url), ...old.filter((p) => !p.enabled)]
}

export function cloneSpec(s: RequestSpec): RequestSpec {
  return JSON.parse(JSON.stringify(s))
}
