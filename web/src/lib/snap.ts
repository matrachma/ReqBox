import type { Auth, Body, Header, KV, SignatureTrace, SNAPMode } from '../types'
import { normalizeSnapAuth } from './spec'

export const SNAP_TEMPLATE_HEADERS: readonly KV[] = [
  { key: 'Content-Type', value: 'application/json', enabled: true },
  { key: 'X-PARTNER-ID', value: '{{partnerId}}', enabled: true },
  { key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true },
]

export const SNAP_OWNED_HEADERS: Record<SNAPMode, readonly string[]> = {
  symmetric: ['X-TIMESTAMP', 'Authorization', 'X-SIGNATURE'],
  asymmetric: ['X-TIMESTAMP', 'X-CLIENT-KEY', 'X-SIGNATURE'],
}

export function appendSnapTemplateHeaders(headers: KV[]): KV[] {
  const existing = new Set(headers.map((h) => h.key.trim().toLowerCase()))
  const additions = SNAP_TEMPLATE_HEADERS.filter((h) => !existing.has(h.key.trim().toLowerCase())).map((h) => ({ ...h }))
  return [...headers, ...additions]
}

export function snapOverriddenHeaders(auth: Auth): Set<string> {
  if (auth.type !== 'snap') return new Set()
  const mode = normalizeSnapAuth(auth).mode
  const owned = mode ? SNAP_OWNED_HEADERS[mode] : undefined
  if (!owned) return new Set()
  return new Set(owned.map((h) => h.toLowerCase()))
}

export function isOverriddenBySnap(key: string, auth: Auth): boolean {
  const name = key.trim().toLowerCase()
  if (!name) return false
  return snapOverriddenHeaders(auth).has(name)
}

function shellQuote(s: string): string {
  if (s === '') return "''"
  return `'${s.replace(/'/g, `'\\''`)}'`
}

export function buildSignedCurl(input: {
  method: string
  url: string
  headers?: KV[]
  sentHeaders?: Header[]
  body?: Body
  signature: SignatureTrace
}): string {
  const method = (input.method || 'GET').trim().toUpperCase() || 'GET'
  const gen = input.signature.generatedHeaders ?? []
  const genNames = new Set(gen.map((h) => h.name.trim().toLowerCase()))

  let hasBody = false
  let bodyContentType: string | undefined
  const bodyArgs: string[] = []

  if (method !== 'HEAD') {
    if (input.signature.minifiedBody !== undefined) {
      if (input.signature.minifiedBody !== '') {
        hasBody = true
        bodyContentType = 'application/json'
        bodyArgs.push(`--data-raw ${shellQuote(input.signature.minifiedBody)}`)
      }
    } else if (input.body) {
      const b = input.body
      switch (b.mode) {
        case 'json':
          if (b.raw) {
            hasBody = true
            bodyContentType = 'application/json'
            bodyArgs.push(`--data-raw ${shellQuote(b.raw)}`)
          }
          break
        case 'raw':
          if (b.raw) {
            hasBody = true
            bodyContentType = b.contentType || 'text/plain'
            bodyArgs.push(`--data-raw ${shellQuote(b.raw)}`)
          }
          break
        case 'form':
          for (const kv of b.form ?? []) {
            if (kv.enabled && kv.key !== '') {
              hasBody = true
              bodyArgs.push(`--data-urlencode ${shellQuote(`${kv.key}=${kv.value}`)}`)
            }
          }
          break
        case 'multipart':
          for (const f of b.multipart ?? []) {
            if (!f.enabled || f.key === '') continue
            hasBody = true
            if (f.type === 'file') {
              const fileName = f.fileName || 'file'
              const val = f.contentType ? `${f.key}=@${fileName};type=${f.contentType}` : `${f.key}=@${fileName}`
              bodyArgs.push(`-F ${shellQuote(val)}`)
            } else {
              bodyArgs.push(`--form-string ${shellQuote(`${f.key}=${f.value}`)}`)
            }
          }
          break
      }
    }
  }

  const headers: { key: string; value: string }[] = []
  if (input.sentHeaders !== undefined) {
    for (const h of input.sentHeaders) {
      const k = h.name.trim()
      if (k === '') continue
      headers.push({ key: k, value: h.value })
    }
  } else {
    for (const h of input.headers ?? []) {
      const k = h.key.trim()
      if (!h.enabled || k === '' || genNames.has(k.toLowerCase())) continue
      headers.push({ key: k, value: h.value })
    }
    for (const h of gen) {
      headers.push({ key: h.name, value: h.value })
    }
  }
  if (bodyContentType && !headers.some((h) => h.key.trim().toLowerCase() === 'content-type')) {
    headers.push({ key: 'Content-Type', value: bodyContentType })
  }

  const parts: string[] = []
  if (method === 'HEAD') {
    parts.push(`curl -I ${shellQuote(input.url)}`)
  } else if ((method === 'GET' && !hasBody) || (method === 'POST' && hasBody)) {
    parts.push(`curl ${shellQuote(input.url)}`)
  } else {
    parts.push(`curl -X ${method} ${shellQuote(input.url)}`)
  }
  for (const h of headers) {
    parts.push(`-H ${shellQuote(`${h.key}: ${h.value}`)}`)
  }
  parts.push(...bodyArgs)
  return parts.join(' \\\n  ')
}
