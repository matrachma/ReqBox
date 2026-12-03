import type { KV } from '../types'

function splitUrl(url: string): { base: string; query: string | null; hash: string } {
  let hash = ''
  const h = url.indexOf('#')
  if (h >= 0) {
    hash = url.slice(h)
    url = url.slice(0, h)
  }
  const q = url.indexOf('?')
  if (q < 0) return { base: url, query: null, hash }
  return { base: url.slice(0, q), query: url.slice(q + 1), hash }
}

/** Parse the query string of a URL into enabled params (raw, undecoded text). */
export function parseQuery(url: string): KV[] {
  const { query } = splitUrl(url)
  if (!query) return []
  return query
    .split('&')
    .filter((p) => p !== '')
    .map((part) => {
      const eq = part.indexOf('=')
      return eq < 0
        ? { key: part, value: '', enabled: true }
        : { key: part.slice(0, eq), value: part.slice(eq + 1), enabled: true }
    })
}

/** Rebuild the URL's query string from enabled params (raw text kept as-is). */
export function setQuery(url: string, params: KV[]): string {
  const { base, hash } = splitUrl(url)
  const parts = params
    .filter((p) => p.enabled && (p.key !== '' || p.value !== ''))
    .map((p) => (p.value === '' ? p.key : `${p.key}=${p.value}`))
  return parts.length ? `${base}?${parts.join('&')}${hash}` : `${base}${hash}`
}
