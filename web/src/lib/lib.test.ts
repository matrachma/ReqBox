import { createHash, createHmac } from 'node:crypto'
import { createServer } from 'node:http'
import { execFile } from 'node:child_process'
import { promisify } from 'node:util'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { compile, pathFromKeys, query } from './jsonpath'
import { parseQuery, setQuery } from './url'
import { describeRequestProxy, formatProxyMeta, inheritProxyLabel, normalizeSnapAuth, normalizeSpec, syncParamsFromUrl } from './spec'
import { bodyKind, prettyMarkup } from './format'
import { applyTheme, parseTheme, resolveTheme, THEME_COLORS } from './theme'
import { appendSnapTemplateHeaders, buildSignedCurl, isOverriddenBySnap, snapOverriddenHeaders } from './snap'

const doc = {
  access_token: 'abc',
  store: {
    book: [
      { category: 'reference', author: 'Rees', price: 8.95 },
      { category: 'fiction', author: 'Waugh', price: 12.99 },
      { category: 'fiction', author: 'Melville', isbn: '0-553', price: 8.99 },
      { category: 'fiction', author: 'Tolkien', isbn: '0-395', price: 22.99 },
    ],
    'weird key': { 'x-y': true },
  },
}

describe('jsonpath', () => {
  const cases: [string, unknown[]][] = [
    ['$.access_token', ['abc']],
    ['access_token', ['abc']],
    ['$.store.book[-1].author', ['Tolkien']],
    ['$.store.book[1:3].author', ['Waugh', 'Melville']],
    ['$.store.book[::-2].author', ['Tolkien', 'Waugh']],
    ['$..author', ['Rees', 'Waugh', 'Melville', 'Tolkien']],
    ['$.store.book[?(@.price < 10)].author', ['Rees', 'Melville']],
    ['$.store.book[?(@.isbn)].author', ['Melville', 'Tolkien']],
    ['$.store.book[?(!@.isbn)].author', ['Rees', 'Waugh']],
    ["$.store.book[?(@.category == 'fiction' && @.price > 20)].author", ['Tolkien']],
    ["$.store['weird key']['x-y']", [true]],
    ['$.nope', []],
  ]
  it.each(cases)('%s', (path, want) => {
    expect(query(doc, path)).toEqual(want)
  })
  it('rejects bad paths', () => {
    for (const bad of ['', '$[', '$.a[?(@.x ==)]', "$['x]", '$.a[x]']) expect(() => compile(bad)).toThrow()
  })
  it('builds paths from keys', () => {
    expect(pathFromKeys(['data', 0, 'weird key', "it's"])).toBe("$.data[0]['weird key']['it\\'s']")
    expect(pathFromKeys(['a\\b', "line\nbreak\tcol\r"])).toBe("$['a\\\\b']['line\\nbreak\\tcol\\r']")
    const p = pathFromKeys(['store', 'weird key', 'x-y'])
    expect(query(doc, p)).toEqual([true])
  })
})

describe('url params sync', () => {
  it('parses and rebuilds the query string', () => {
    const url = 'https://x.io/a?b=1&c=&d&e={{v}}#frag'
    const ps = parseQuery(url)
    expect(ps.map((p) => [p.key, p.value])).toEqual([
      ['b', '1'],
      ['c', ''],
      ['d', ''],
      ['e', '{{v}}'],
    ])
    expect(setQuery(url, [{ key: 'z', value: '9', enabled: true }, { key: 'off', value: '1', enabled: false }])).toBe(
      'https://x.io/a?z=9#frag',
    )
    expect(setQuery('https://x.io/a?q=1', [])).toBe('https://x.io/a')
  })
  it('keeps disabled params when the URL changes', () => {
    const old = [
      { key: 'a', value: '1', enabled: true },
      { key: 'off', value: 'x', enabled: false },
    ]
    expect(syncParamsFromUrl('http://h/?a=2&b=3', old)).toEqual([
      { key: 'a', value: '2', enabled: true },
      { key: 'b', value: '3', enabled: true },
      { key: 'off', value: 'x', enabled: false },
    ])
  })
  it('normalizes partial specs', () => {
    const s = normalizeSpec({ url: 'h/?x=1', method: 'post' })
    expect(s.method).toBe('POST')
    expect(s.params).toHaveLength(1)
    expect(s.options.verifySSL).toBe(true)
    expect(s.options.proxy).toBe('')
  })
  it('defaults options.proxy to empty string and preserves explicit choices', () => {
    expect(normalizeSpec({ options: { timeoutMs: 5000, followRedirects: false, verifySSL: true } as never }).options.proxy).toBe('')
    expect(normalizeSpec({ options: { timeoutMs: 5000, followRedirects: true, verifySSL: true, proxy: 'direct' } }).options.proxy).toBe('direct')
    expect(normalizeSpec({ options: { timeoutMs: 5000, followRedirects: true, verifySSL: true, proxy: '7' } }).options.proxy).toBe('7')
  })
  it('defaults SNAP auth mode and timestampOffset while preserving explicit SNAP values and leaving non-SNAP empty', () => {
    const snapDef = normalizeSpec({ auth: { type: 'snap' } })
    expect(snapDef.auth).toEqual({ type: 'snap', mode: 'symmetric', timestampOffset: '+07:00' })

    const snapBlank = normalizeSpec({
      auth: {
        type: 'snap',
        mode: '' as never,
        timestampOffset: '   ',
        clientSecret: '{{clientSecret}}',
        accessToken: '{{accessToken}}',
      },
    })
    expect(snapBlank.auth.mode).toBe('symmetric')
    expect(snapBlank.auth.timestampOffset).toBe('+07:00')
    expect(snapBlank.auth.clientSecret).toBe('{{clientSecret}}')
    expect(snapBlank.auth.accessToken).toBe('{{accessToken}}')

    const snapCustom = normalizeSpec({
      auth: {
        type: 'snap',
        mode: 'asymmetric',
        clientId: '{{clientId}}',
        privateKey: '{{privateKey}}',
        timestampOffset: '-05:00',
      },
    })
    expect(snapCustom.auth).toEqual({
      type: 'snap',
      mode: 'asymmetric',
      clientId: '{{clientId}}',
      privateKey: '{{privateKey}}',
      timestampOffset: '-05:00',
    })

    const nonSnap = normalizeSpec({ auth: { type: 'bearer', token: 't' } })
    expect(nonSnap.auth.mode).toBeUndefined()
    expect(nonSnap.auth.timestampOffset).toBeUndefined()
  })

  it('normalizes SNAP auth directly via normalizeSnapAuth', () => {
    expect(normalizeSnapAuth({})).toEqual({
      type: 'snap',
      mode: 'symmetric',
      timestampOffset: '+07:00',
    })
    expect(
      normalizeSnapAuth({
        type: 'none',
        mode: '  ' as never,
        timestampOffset: '',
        clientId: '{{clientId}}',
      }),
    ).toEqual({
      type: 'snap',
      mode: 'symmetric',
      timestampOffset: '+07:00',
      clientId: '{{clientId}}',
    })
    expect(
      normalizeSnapAuth({
        type: 'snap',
        mode: 'asymmetric',
        timestampOffset: '-05:00',
        privateKey: '{{privateKey}}',
      }),
    ).toEqual({
      type: 'snap',
      mode: 'asymmetric',
      timestampOffset: '-05:00',
      privateKey: '{{privateKey}}',
    })
  })
})

describe('proxy labels', () => {
  it('formats response and history proxy metadata', () => {
    expect(formatProxyMeta(undefined)).toBe('')
    expect(formatProxyMeta('')).toBe('')
    expect(formatProxyMeta('direct')).toBe('direct')
    expect(formatProxyMeta('env')).toBe('env')
    expect(formatProxyMeta('Burp')).toBe('via Burp')
  })

  it('resolves per-request proxy display state including inherit default and missing ids', () => {
    const proxies = [
      { id: 1, name: 'Burp' },
      { id: 2, name: 'Corp' },
    ]
    expect(inheritProxyLabel(proxies, null)).toBe('Inherit (env)')
    expect(inheritProxyLabel(proxies, 1)).toBe('Inherit (default: Burp)')
    expect(inheritProxyLabel(proxies, 999)).toBe('Inherit (env)')

    expect(describeRequestProxy('', proxies)).toEqual({ kind: 'inherit', label: 'Inherit (env)' })
    expect(describeRequestProxy('', proxies, 1)).toEqual({ kind: 'inherit', label: 'Inherit (default: Burp)' })
    expect(describeRequestProxy('direct', proxies, 1)).toEqual({ kind: 'direct', label: 'Direct' })
    expect(describeRequestProxy('2', proxies, 1)).toEqual({ kind: 'proxy', label: 'Corp' })
    expect(describeRequestProxy('99', proxies, 1)).toEqual({ kind: 'missing', label: 'Missing (#99)' })
    expect(describeRequestProxy('99', [], 1, false)).toEqual({ kind: 'loading', label: 'Proxy #99' })
    expect(describeRequestProxy('99', [], 1, true)).toEqual({ kind: 'missing', label: 'Missing (#99)' })
    expect(describeRequestProxy('2', proxies, 1, false)).toEqual({ kind: 'proxy', label: 'Corp' })
  })
})

describe('format', () => {
  it('detects body kinds', () => {
    expect(bodyKind('application/json; charset=utf-8', '{}', 'utf8')).toBe('json')
    expect(bodyKind('text/plain', '[1,2]', 'utf8')).toBe('json')
    expect(bodyKind('', '<?xml version="1.0"?><a/>', 'utf8')).toBe('xml')
    expect(bodyKind('image/png', '', 'base64')).toBe('image')
    expect(bodyKind('application/octet-stream', '', 'base64')).toBe('binary')
  })
  it('pretty prints markup', () => {
    expect(prettyMarkup('<a><b>1</b><c/></a>')).toBe('<a>\n  <b>1</b>\n  <c/>\n</a>')
  })
})

describe('theme', () => {
  it('parses stored theme with fallback to system', () => {
    expect(parseTheme('dark')).toBe('dark')
    expect(parseTheme('light')).toBe('light')
    expect(parseTheme('system')).toBe('system')
    expect(parseTheme(null)).toBe('system')
    expect(parseTheme(undefined)).toBe('system')
    expect(parseTheme('')).toBe('system')
    expect(parseTheme('invalid')).toBe('system')
  })

  it('resolves preference with system scheme', () => {
    expect(resolveTheme('dark', false)).toBe('dark')
    expect(resolveTheme('dark', true)).toBe('dark')
    expect(resolveTheme('light', false)).toBe('light')
    expect(resolveTheme('light', true)).toBe('light')
    expect(resolveTheme('system', true)).toBe('dark')
    expect(resolveTheme('system', false)).toBe('light')
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('applies data-theme, colorScheme, and meta theme-color on document', () => {
    const makeDoc = () => {
      const rootAttrs = new Map<string, string>()
      const themeMetaAttrs = new Map<string, string>()
      const schemeMetaAttrs = new Map<string, string>()
      const style = { colorScheme: '' }
      return {
        rootAttrs,
        themeMetaAttrs,
        schemeMetaAttrs,
        style,
        doc: {
          documentElement: {
            style,
            setAttribute: (k: string, v: string) => rootAttrs.set(k, v),
          },
          querySelector: (sel: string) => {
            if (sel === 'meta[name="theme-color"]') return { setAttribute: (k: string, v: string) => themeMetaAttrs.set(k, v) }
            if (sel === 'meta[name="color-scheme"]') return { setAttribute: (k: string, v: string) => schemeMetaAttrs.set(k, v) }
            return null
          },
        },
      }
    }

    const light = makeDoc()
    expect(applyTheme('light', light.doc)).toBe('light')
    expect(light.rootAttrs.get('data-theme')).toBe('light')
    expect(light.style.colorScheme).toBe('light')
    expect(light.themeMetaAttrs.get('content')).toBe(THEME_COLORS.light)
    expect(light.schemeMetaAttrs.get('content')).toBe('light')

    const dark = makeDoc()
    vi.stubGlobal('document', dark.doc)
    expect(applyTheme('dark')).toBe('dark')
    expect(dark.rootAttrs.get('data-theme')).toBe('dark')
    expect(dark.style.colorScheme).toBe('dark')
    expect(dark.themeMetaAttrs.get('content')).toBe(THEME_COLORS.dark)
    expect(dark.schemeMetaAttrs.get('content')).toBe('dark')
  })
})

describe('snap headers', () => {
  it('inserts SNAP template headers into an empty list without mutating input', () => {
    const input: { key: string; value: string; enabled: boolean }[] = []
    const out = appendSnapTemplateHeaders(input)
    expect(out).toEqual([
      { key: 'Content-Type', value: 'application/json', enabled: true },
      { key: 'X-PARTNER-ID', value: '{{partnerId}}', enabled: true },
      { key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true },
    ])
    expect(out).not.toBe(input)
    expect(input).toEqual([])
  })

  it('preserves existing headers matching case-insensitively (trimmed) and avoids duplicates on re-run', () => {
    const existing = [
      { key: 'Accept', value: 'application/json', enabled: true },
      { key: '  content-type ', value: 'text/plain', enabled: true },
      { key: 'x-partner-id', value: 'custom-partner', enabled: false },
    ]
    const first = appendSnapTemplateHeaders(existing)
    expect(first).toEqual([
      { key: 'Accept', value: 'application/json', enabled: true },
      { key: '  content-type ', value: 'text/plain', enabled: true },
      { key: 'x-partner-id', value: 'custom-partner', enabled: false },
      { key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true },
    ])
    expect(existing).toHaveLength(3)

    const second = appendSnapTemplateHeaders(first)
    expect(second).toEqual(first)
    expect(second).not.toBe(first)
  })

  it('returns overridden header sets per SNAP mode and empty set for unknown or non-SNAP auth', () => {
    expect(snapOverriddenHeaders({ type: 'snap', mode: 'symmetric' })).toEqual(
      new Set(['x-timestamp', 'authorization', 'x-signature']),
    )
    expect(snapOverriddenHeaders({ type: 'snap' })).toEqual(
      new Set(['x-timestamp', 'authorization', 'x-signature']),
    )
    expect(snapOverriddenHeaders({ type: 'snap', mode: '   ' as never })).toEqual(
      new Set(['x-timestamp', 'authorization', 'x-signature']),
    )
    expect(snapOverriddenHeaders({ type: 'snap', mode: 'asymmetric' })).toEqual(
      new Set(['x-timestamp', 'x-client-key', 'x-signature']),
    )
    expect(snapOverriddenHeaders({ type: 'snap', mode: '  Asymmetric ' as never })).toEqual(
      new Set(['x-timestamp', 'x-client-key', 'x-signature']),
    )
    expect(snapOverriddenHeaders({ type: 'snap', mode: 'bogus' as never })).toEqual(new Set())

    expect(snapOverriddenHeaders({ type: 'none' })).toEqual(new Set())
    expect(snapOverriddenHeaders({ type: 'bearer', token: 't', mode: 'symmetric' })).toEqual(new Set())
    expect(snapOverriddenHeaders({ type: 'basic', username: 'u', password: 'p', mode: 'asymmetric' })).toEqual(new Set())
    expect(snapOverriddenHeaders({ type: 'apikey', key: 'X-API-Key', value: 'v', in: 'header' })).toEqual(new Set())
  })

  it('normalizes mixed-case SNAP auth mode and timestampOffset via normalizeSnapAuth', () => {
    expect(normalizeSnapAuth({ mode: '  Asymmetric ' as never, timestampOffset: '  -05:00 ' })).toMatchObject({
      type: 'snap',
      mode: 'asymmetric',
      timestampOffset: '-05:00',
    })
    expect(normalizeSnapAuth({ mode: ' {{snapMode}} ' as never })).toMatchObject({
      type: 'snap',
      mode: '{{snapMode}}',
      timestampOffset: '+07:00',
    })
  })

  it('checks whether a header key is overridden by SNAP case-insensitively and trimmed', () => {
    const sym = { type: 'snap', mode: 'symmetric' } as const
    expect(isOverriddenBySnap('X-Timestamp', sym)).toBe(true)
    expect(isOverriddenBySnap('  authorization ', sym)).toBe(true)
    expect(isOverriddenBySnap('X-SIGNATURE', sym)).toBe(true)
    expect(isOverriddenBySnap('X-CLIENT-KEY', sym)).toBe(false)
    expect(isOverriddenBySnap('X-PARTNER-ID', sym)).toBe(false)
    expect(isOverriddenBySnap('Content-Type', sym)).toBe(false)
    expect(isOverriddenBySnap('X-EXTERNAL-ID', sym)).toBe(false)
    expect(isOverriddenBySnap('   ', sym)).toBe(false)

    const asym = { type: 'snap', mode: 'asymmetric' } as const
    expect(isOverriddenBySnap('x-timestamp', asym)).toBe(true)
    expect(isOverriddenBySnap(' X-Client-Key ', asym)).toBe(true)
    expect(isOverriddenBySnap('x-signature', asym)).toBe(true)
    expect(isOverriddenBySnap('Authorization', asym)).toBe(false)

    expect(isOverriddenBySnap('X-TIMESTAMP', { type: 'none' })).toBe(false)
    expect(isOverriddenBySnap('Authorization', { type: 'bearer', token: 't', mode: 'symmetric' })).toBe(false)
  })
})

describe('buildSignedCurl', () => {
  it('renders symmetric POST with minifiedBody, generated header overrides, and single-quote escaping', () => {
    const cmd = buildSignedCurl({
      method: 'POST',
      url: 'https://bank.test/v1.0/transfer?q=1',
      headers: [
        { key: 'X-PARTNER-ID', value: 'PARTNER-01', enabled: true },
        { key: 'X-Disabled', value: 'skip', enabled: false },
        { key: 'x-timestamp', value: 'stale-ts', enabled: true },
        { key: 'authorization', value: 'Bearer stale', enabled: true },
        { key: 'X-SIGNATURE', value: 'stale-sig', enabled: true },
      ],
      body: { mode: 'json', raw: '{\n  "note": "it\'s ok"\n}' },
      signature: {
        mode: 'symmetric',
        timestamp: '2026-09-10T11:05:06+07:00',
        stringToSign: 'POST:/v1.0/transfer:tok:hash:2026-09-10T11:05:06+07:00',
        bodyHash: 'hash',
        minifiedBody: '{"note":"it\'s ok"}',
        generatedHeaders: [
          { name: 'X-TIMESTAMP', value: '2026-09-10T11:05:06+07:00' },
          { name: 'Authorization', value: 'Bearer tok' },
          { name: 'X-SIGNATURE', value: 'sig-hex' },
        ],
      },
    })

    expect(cmd).toContain("curl 'https://bank.test/v1.0/transfer?q=1'")
    expect(cmd).toContain("-H 'X-PARTNER-ID: PARTNER-01'")
    expect(cmd).toContain("-H 'X-TIMESTAMP: 2026-09-10T11:05:06+07:00'")
    expect(cmd).toContain("-H 'Authorization: Bearer tok'")
    expect(cmd).toContain("-H 'X-SIGNATURE: sig-hex'")
    expect(cmd).toContain("-H 'Content-Type: application/json'")
    expect(cmd).toContain(`--data-raw '{"note":"it'\\''s ok"}'`)
    expect(cmd).not.toContain('stale-ts')
    expect(cmd).not.toContain('Bearer stale')
    expect(cmd).not.toContain('X-Disabled')
  })

  it('handles symmetric empty body, HEAD requests, and asymmetric JSON body', () => {
    const emptyPut = buildSignedCurl({
      method: 'PUT',
      url: 'https://bank.test/v1/status',
      headers: [],
      body: { mode: 'none' },
      signature: {
        mode: 'symmetric',
        timestamp: '2026-09-10T11:05:06+07:00',
        stringToSign: 'sts',
        bodyHash: 'e3b0c4',
        minifiedBody: '',
        generatedHeaders: [{ name: 'X-SIGNATURE', value: 'sig' }],
      },
    })
    expect(emptyPut).toContain("curl -X PUT 'https://bank.test/v1/status'")
    expect(emptyPut).not.toContain('--data-raw')
    expect(emptyPut).not.toContain('Content-Type')

    const headReq = buildSignedCurl({
      method: 'HEAD',
      url: 'https://bank.test/v1/ping',
      headers: [],
      body: { mode: 'json', raw: '{"ignored":true}' },
      signature: {
        mode: 'symmetric',
        timestamp: '2026-09-10T11:05:06+07:00',
        stringToSign: 'sts',
        bodyHash: 'e3b0c4',
        minifiedBody: '',
        generatedHeaders: [{ name: 'X-SIGNATURE', value: 'sig' }],
      },
    })
    expect(headReq).toContain("curl -I 'https://bank.test/v1/ping'")
    expect(headReq).not.toContain('--data-raw')

    const asym = buildSignedCurl({
      method: 'POST',
      url: 'https://bank.test/v1.0/access-token/b2b',
      headers: [{ key: 'X-CLIENT-KEY', value: 'stale-key', enabled: true }],
      body: { mode: 'json', raw: '{"grantType":"client_credentials"}' },
      signature: {
        mode: 'asymmetric',
        timestamp: '2026-09-10T11:05:06+07:00',
        stringToSign: 'cid|2026-09-10T11:05:06+07:00',
        generatedHeaders: [
          { name: 'X-TIMESTAMP', value: '2026-09-10T11:05:06+07:00' },
          { name: 'X-CLIENT-KEY', value: 'cid' },
          { name: 'X-SIGNATURE', value: 'rsa-sig' },
        ],
      },
    })
    expect(asym).toContain("-H 'X-CLIENT-KEY: cid'")
    expect(asym).toContain(`--data-raw '{"grantType":"client_credentials"}'`)
    expect(asym).not.toContain('stale-key')
  })

  it('prefers resolved sentHeaders for live execution and falls back to headers when omitted (history)', () => {
    const trace = {
      mode: 'symmetric' as const,
      timestamp: '2026-09-10T11:05:06+07:00',
      stringToSign: 'POST:/v1.0/transfer:tok:hash:2026-09-10T11:05:06+07:00',
      bodyHash: 'hash',
      minifiedBody: '{"amount":100}',
      generatedHeaders: [
        { name: 'X-TIMESTAMP', value: '2026-09-10T11:05:06+07:00' },
        { name: 'Authorization', value: 'Bearer tok' },
        { name: 'X-SIGNATURE', value: 'sig-hex' },
      ],
    }
    const unresolvedHeaders = [
      { key: 'Content-Type', value: 'application/json', enabled: true },
      { key: 'X-PARTNER-ID', value: '{{partnerId}}', enabled: true },
      { key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true },
      { key: 'X-TIMESTAMP', value: 'stale', enabled: true },
    ]

    const liveCmd = buildSignedCurl({
      method: 'POST',
      url: 'https://bank.test/v1.0/transfer',
      headers: unresolvedHeaders,
      sentHeaders: [
        { name: 'Content-Type', value: 'application/json' },
        { name: 'X-PARTNER-ID', value: 'PARTNER-01' },
        { name: 'X-EXTERNAL-ID', value: '04829173650192837465' },
        { name: 'X-TIMESTAMP', value: '2026-09-10T11:05:06+07:00' },
        { name: 'Authorization', value: 'Bearer tok' },
        { name: 'X-SIGNATURE', value: 'sig-hex' },
      ],
      signature: trace,
    })
    expect(liveCmd).toContain("-H 'X-PARTNER-ID: PARTNER-01'")
    expect(liveCmd).toContain("-H 'X-EXTERNAL-ID: 04829173650192837465'")
    expect(liveCmd).not.toContain('{{partnerId}}')
    expect(liveCmd).not.toContain('{{$randomDigits:20}}')
    expect(liveCmd).not.toContain('stale')

    const historyCmd = buildSignedCurl({
      method: 'POST',
      url: 'https://bank.test/v1.0/transfer',
      headers: unresolvedHeaders,
      signature: trace,
    })
    expect(historyCmd).toContain("-H 'X-PARTNER-ID: {{partnerId}}'")
    expect(historyCmd).toContain("-H 'X-EXTERNAL-ID: {{$randomDigits:20}}'")
    expect(historyCmd).toContain("-H 'X-SIGNATURE: sig-hex'")
    expect(historyCmd).not.toContain('stale')
  })

  it('uses resolved sentBody for asymmetric live execution and spec body when omitted', () => {
    const trace = {
      mode: 'asymmetric' as const,
      timestamp: '2026-09-10T11:05:06+07:00',
      stringToSign: 'cid|2026-09-10T11:05:06+07:00',
      generatedHeaders: [
        { name: 'X-TIMESTAMP', value: '2026-09-10T11:05:06+07:00' },
        { name: 'X-CLIENT-KEY', value: 'cid' },
        { name: 'X-SIGNATURE', value: 'rsa-sig' },
      ],
    }

    const liveCmd = buildSignedCurl({
      method: 'POST',
      url: 'https://bank.test/v1.0/access-token/b2b',
      sentHeaders: trace.generatedHeaders,
      body: { mode: 'json', raw: '{"grantType":"client_credentials","ref":"1234567890"}' },
      signature: trace,
    })
    expect(liveCmd).toContain(`--data-raw '{"grantType":"client_credentials","ref":"1234567890"}'`)

    const histCmd = buildSignedCurl({
      method: 'POST',
      url: 'https://bank.test/v1.0/access-token/b2b',
      headers: [],
      body: { mode: 'json', raw: '{"grantType":"client_credentials","ref":"{{$randomDigits:10}}"}' },
      signature: trace,
    })
    expect(histCmd).toContain(`--data-raw '{"grantType":"client_credentials","ref":"{{$randomDigits:10}}"}'`)
  })

  it('replays generated signed cURL with resolved dynamic header against an HTTP server and matches HMAC signature', async () => {
    const clientSecret = 'replay-secret-123'
    const accessToken = 'replay-token-abc'
    const ts = '2026-09-10T11:05:06+07:00'
    const resolvedPartnerId = 'PARTNER-01'
    const resolvedExternalId = '04829173650192837465'
    const minifiedBody = `{"externalId":"${resolvedExternalId}","note":"it's ok","amount":100}`
    const bodyHash = createHash('sha256').update(minifiedBody).digest('hex')
    const stringToSign = `POST:/v1.0/debit/transfer:${accessToken}:${bodyHash}:${ts}`
    const sigHex = createHmac('sha512', clientSecret).update(stringToSign).digest('hex')

    let received: { method?: string; url?: string; headers: Record<string, string | string[] | undefined>; body: string } | null = null
    const server = createServer((req, res) => {
      const chunks: Buffer[] = []
      req.on('data', (c: Buffer) => chunks.push(c))
      req.on('end', () => {
        received = {
          method: req.method,
          url: req.url,
          headers: req.headers,
          body: Buffer.concat(chunks).toString('utf8'),
        }
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end('{"ok":true}')
      })
    })
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
    try {
      const addr = server.address()
      const port = typeof addr === 'object' && addr ? addr.port : 0
      const cmd = buildSignedCurl({
        method: 'POST',
        url: `http://127.0.0.1:${port}/v1.0/debit/transfer?foo=bar`,
        headers: [
          { key: 'Content-Type', value: 'application/json', enabled: true },
          { key: 'X-PARTNER-ID', value: '{{partnerId}}', enabled: true },
          { key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true },
          { key: 'X-TIMESTAMP', value: 'stale', enabled: true },
        ],
        sentHeaders: [
          { name: 'Content-Type', value: 'application/json' },
          { name: 'X-PARTNER-ID', value: resolvedPartnerId },
          { name: 'X-EXTERNAL-ID', value: resolvedExternalId },
          { name: 'X-TIMESTAMP', value: ts },
          { name: 'Authorization', value: `Bearer ${accessToken}` },
          { name: 'X-SIGNATURE', value: sigHex },
        ],
        body: { mode: 'json', raw: '{\n  "externalId": "{{$randomDigits:20}}",\n  "note": "it\'s ok",\n  "amount": 100\n}' },
        signature: {
          mode: 'symmetric',
          timestamp: ts,
          stringToSign,
          bodyHash,
          minifiedBody,
          generatedHeaders: [
            { name: 'X-TIMESTAMP', value: ts },
            { name: 'Authorization', value: `Bearer ${accessToken}` },
            { name: 'X-SIGNATURE', value: sigHex },
          ],
        },
      })
      expect(cmd).not.toContain('{{')
      const execFileAsync = promisify(execFile)
      const { stdout } = await execFileAsync('sh', ['-c', cmd], {
        encoding: 'utf8',
        env: { PATH: process.env.PATH },
        timeout: 5000,
      })
      expect(stdout).toBe('{"ok":true}')
      expect(received).toMatchObject({
        method: 'POST',
        url: '/v1.0/debit/transfer?foo=bar',
        body: minifiedBody,
      })
      expect(received!.headers['x-partner-id']).toBe(resolvedPartnerId)
      expect(received!.headers['x-external-id']).toBe(resolvedExternalId)
      expect(received!.headers['x-timestamp']).toBe(ts)
      expect(received!.headers['authorization']).toBe(`Bearer ${accessToken}`)
      expect(received!.headers['x-signature']).toBe(sigHex)
      expect(received!.headers['content-type']).toBe('application/json')
    } finally {
      await new Promise<void>((resolve) => server.close(() => resolve()))
    }
  })
})
