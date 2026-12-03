import { describe, expect, it } from 'vitest'
import { compile, pathFromKeys, query } from './jsonpath'
import { parseQuery, setQuery } from './url'
import { normalizeSpec, syncParamsFromUrl } from './spec'
import { bodyKind, prettyMarkup } from './format'
import { applyTheme, parseThemePref, resolveTheme, THEME_COLORS } from './theme'
import { isProxyMissing, proxyBadge, proxyChoiceLabel, viaLabel } from './proxy'
import type { Proxy } from '../types'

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
  })
  it('defaults options.proxy to inherit', () => {
    expect(normalizeSpec({ url: 'h' }).options.proxy).toBe('')
    // legacy specs with options but no proxy field
    expect(normalizeSpec({ url: 'h', options: { timeoutMs: 5, followRedirects: false, verifySSL: true } as never }).options.proxy).toBe('')
    expect(normalizeSpec({ url: 'h', options: { timeoutMs: 5, followRedirects: false, verifySSL: true, proxy: 'direct' } }).options.proxy).toBe(
      'direct',
    )
  })
})

/** Just enough of a Document for applyTheme. */
function fakeDocument(withMeta: boolean) {
  const metas: Record<string, { name: string; content: string }> = {}
  if (withMeta) {
    metas['theme-color'] = { name: 'theme-color', content: '' }
    metas['color-scheme'] = { name: 'color-scheme', content: '' }
  }
  const doc = {
    documentElement: { dataset: {} as Record<string, string> },
    head: { appendChild: (m: { name: string; content: string }) => (metas[m.name] = m) },
    createElement: () => ({ name: '', content: '' }),
    querySelector: (sel: string) => metas[/name="([^"]+)"/.exec(sel)![1]] ?? null,
  }
  return { doc: doc as unknown as Document, metas, root: doc.documentElement }
}

describe('theme', () => {
  it('parses the stored preference with a system fallback', () => {
    expect(parseThemePref('light')).toBe('light')
    expect(parseThemePref('dark')).toBe('dark')
    expect(parseThemePref('system')).toBe('system')
    expect(parseThemePref(null)).toBe('system')
    expect(parseThemePref('LIGHT')).toBe('system')
    expect(parseThemePref(42)).toBe('system')
  })
  it('resolves the preference against the system scheme', () => {
    expect(resolveTheme('system', true)).toBe('dark')
    expect(resolveTheme('system', false)).toBe('light')
    expect(resolveTheme('light', true)).toBe('light')
    expect(resolveTheme('dark', false)).toBe('dark')
  })
  it('writes data-theme and the theme-color meta', () => {
    const { doc, metas, root } = fakeDocument(true)
    applyTheme('light', doc)
    expect(root.dataset.theme).toBe('light')
    expect(metas['theme-color'].content).toBe(THEME_COLORS.light)
    expect(metas['color-scheme'].content).toBe('light')
    applyTheme('dark', doc)
    expect(root.dataset.theme).toBe('dark')
    expect(metas['theme-color'].content).toBe(THEME_COLORS.dark)
  })
  it('creates the theme-color meta when missing', () => {
    const { doc, metas } = fakeDocument(false)
    applyTheme('light', doc)
    expect(metas['theme-color'].content).toBe(THEME_COLORS.light)
  })
})

describe('proxy labels', () => {
  const proxies: Proxy[] = [
    { id: 1, name: 'Burp', url: 'http://127.0.0.1:8080', username: '', hasPassword: false, createdAt: '' },
    { id: 2, name: 'Tunnel', url: 'socks5h://127.0.0.1:1080', username: 'me', hasPassword: true, createdAt: '' },
  ]
  it('labels the per-request choice', () => {
    expect(proxyChoiceLabel('', proxies, 1)).toBe('Inherit (default: Burp)')
    expect(proxyChoiceLabel('', proxies, null)).toBe('Inherit (no default)')
    expect(proxyChoiceLabel('', proxies, 99)).toBe('Inherit (no default)')
    expect(proxyChoiceLabel('direct', proxies, 1)).toBe('Direct')
    expect(proxyChoiceLabel('2', proxies, 1)).toBe('Tunnel')
    expect(proxyChoiceLabel('7', proxies, 1)).toBe('Missing proxy #7')
  })
  it('flags dangling references', () => {
    expect(isProxyMissing('7', proxies)).toBe(true)
    expect(isProxyMissing('1', proxies)).toBe(false)
    expect(isProxyMissing('', proxies)).toBe(false)
    expect(isProxyMissing('direct', [])).toBe(false)
  })
  it('shows a URL-bar badge only for non-inherit routes', () => {
    expect(proxyBadge('', proxies)).toBeNull()
    expect(proxyBadge('direct', proxies)).toEqual({ text: 'direct', missing: false })
    expect(proxyBadge('1', proxies)).toEqual({ text: 'Burp', missing: false })
    expect(proxyBadge('7', proxies)).toEqual({ text: 'missing', missing: true })
  })
  it('labels the proxy actually used', () => {
    expect(viaLabel('Burp')).toBe('via Burp')
    expect(viaLabel('direct')).toBe('direct')
    expect(viaLabel('env')).toBe('via env proxy')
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
