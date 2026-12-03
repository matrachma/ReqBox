import { describe, expect, it } from 'vitest'
import { compile, pathFromKeys, query } from './jsonpath'
import { parseQuery, setQuery } from './url'
import { normalizeSpec, syncParamsFromUrl } from './spec'
import { bodyKind, prettyMarkup } from './format'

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
