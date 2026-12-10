import type { Auth, KV } from '../types'

export const SNAP_TEMPLATE_HEADERS: readonly KV[] = [
  { key: 'Content-Type', value: 'application/json', enabled: true },
  { key: 'X-PARTNER-ID', value: '{{partnerId}}', enabled: true },
  { key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true },
]

export function appendSnapTemplateHeaders(headers: KV[]): KV[] {
  const existing = new Set(headers.map((h) => h.key.trim().toLowerCase()))
  const additions = SNAP_TEMPLATE_HEADERS.filter((h) => !existing.has(h.key.trim().toLowerCase())).map((h) => ({ ...h }))
  return [...headers, ...additions]
}

export function snapOverriddenHeaders(auth: Auth): Set<string> {
  if (auth.type !== 'snap') return new Set()
  const mode = auth.mode?.trim() || 'symmetric'
  if (mode === 'asymmetric') {
    return new Set(['x-timestamp', 'x-client-key', 'x-signature'])
  }
  if (mode === 'symmetric') {
    return new Set(['x-timestamp', 'authorization', 'x-signature'])
  }
  return new Set(['x-timestamp', 'x-signature'])
}

export function isOverriddenBySnap(key: string, auth: Auth): boolean {
  const name = key.trim().toLowerCase()
  if (!name) return false
  return snapOverriddenHeaders(auth).has(name)
}
