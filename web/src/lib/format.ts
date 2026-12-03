export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

export function formatMs(ms: number): string {
  if (ms < 1) return `${ms.toFixed(2)} ms`
  if (ms < 1000) return `${Math.round(ms)} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

export function timeAgo(iso: string): string {
  const t = new Date(iso).getTime()
  const s = Math.max(0, (Date.now() - t) / 1000)
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)}m ago`
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`
  return new Date(iso).toLocaleDateString()
}

export type BodyKind = 'json' | 'xml' | 'html' | 'image' | 'text' | 'binary'

export function bodyKind(contentType: string, body: string, encoding: string): BodyKind {
  const ct = contentType.toLowerCase()
  if (ct.startsWith('image/')) return 'image'
  if (encoding === 'base64') return 'binary'
  if (ct.includes('json')) return 'json'
  if (ct.includes('html')) return 'html'
  if (ct.includes('xml')) return 'xml'
  const t = body.trimStart()
  if ((t.startsWith('{') || t.startsWith('[')) && tryParseJSON(body) !== undefined) return 'json'
  if (t.startsWith('<?xml')) return 'xml'
  if (/^<!doctype html|^<html/i.test(t)) return 'html'
  return 'text'
}

export function tryParseJSON(s: string): unknown {
  try {
    return JSON.parse(s)
  } catch {
    return undefined
  }
}

/** Lightweight XML/HTML pretty printer (indentation only). */
export function prettyMarkup(src: string): string {
  if (src.length > 2_000_000) return src
  const tokens = src.replace(/>\s+</g, '><').split(/(?=<)|(?<=>)/)
  let depth = 0
  const out: string[] = []
  for (const raw of tokens) {
    const tok = raw.trim()
    if (!tok) continue
    if (/^<\//.test(tok)) depth = Math.max(0, depth - 1)
    out.push('  '.repeat(depth) + tok)
    if (/^<[^!?/][^>]*>$/.test(tok) && !tok.endsWith('/>') && !/^<(br|hr|img|input|meta|link|area|base|col|embed|source|track|wbr)\b/i.test(tok))
      depth++
  }
  // collapse "<a>text</a>" back onto one line
  return out.join('\n').replace(/(<([\w:-]+)[^>]*>)\n\s*([^<\n]+)\n\s*(<\/\2>)/g, '$1$3$4')
}

export function prettyBody(kind: BodyKind, body: string): string {
  if (kind === 'json') {
    const v = tryParseJSON(body)
    return v === undefined ? body : JSON.stringify(v, null, 2)
  }
  if (kind === 'xml' || kind === 'html') return prettyMarkup(body)
  return body
}

export function statusClass(status: number): string {
  if (status >= 500) return 'text-red-400'
  if (status >= 400) return 'text-orange-400'
  if (status >= 300) return 'text-sky-400'
  if (status >= 200) return 'text-emerald-400'
  return 'text-zinc-400'
}

export const METHOD_COLORS: Record<string, string> = {
  GET: 'text-emerald-400',
  POST: 'text-amber-400',
  PUT: 'text-sky-400',
  PATCH: 'text-violet-400',
  DELETE: 'text-red-400',
  HEAD: 'text-teal-400',
  OPTIONS: 'text-pink-400',
}

export function methodColor(m: string): string {
  return METHOD_COLORS[m.toUpperCase()] ?? 'text-zinc-300'
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    /* fall through */
  }
  // Fallback for plain-http LAN access where the async clipboard API is unavailable.
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  return ok
}

export function downloadBlob(data: BlobPart, fileName: string, type = 'application/octet-stream') {
  const url = URL.createObjectURL(new Blob([data], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = fileName
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function base64ToBytes(b64: string): Uint8Array<ArrayBuffer> {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}
