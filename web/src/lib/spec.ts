import type { KV, RequestSpec } from '../types'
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

/** Fill in missing fields and re-derive enabled params from the URL. */
export function normalizeSpec(s: Partial<RequestSpec> | null | undefined): RequestSpec {
  const d = newSpec()
  const spec: RequestSpec = {
    ...d,
    ...s,
    method: (s?.method || 'GET').toUpperCase(),
    url: s?.url ?? '',
    params: s?.params ?? [],
    headers: s?.headers ?? [],
    auth: { ...d.auth, ...s?.auth },
    body: { ...d.body, ...s?.body },
    // proxy '' means inherit; never default it to 'direct' (that would bypass the default proxy)
    options: { ...d.options, ...s?.options, proxy: s?.options?.proxy ?? '' },
    extractions: s?.extractions ?? [],
  }
  spec.params = syncParamsFromUrl(spec.url, spec.params)
  return spec
}

/** Enabled params come from the URL; disabled ones are kept from the old list. */
export function syncParamsFromUrl(url: string, old: KV[]): KV[] {
  return [...parseQuery(url), ...old.filter((p) => !p.enabled)]
}

export function cloneSpec(s: RequestSpec): RequestSpec {
  return JSON.parse(JSON.stringify(s))
}
