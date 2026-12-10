import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { api } from '../api'
import { useApp } from '../store'
import type { ExecuteResult, HistoryEntry, SignatureTrace } from '../types'
import { ResultView, SignatureView } from './ResponseViewer'

const sampleTrace: SignatureTrace = {
  mode: 'symmetric',
  timestamp: '2026-08-01T12:00:00+07:00',
  stringToSign: 'POST:/v1/pay:tok123:abcd1234:2026-08-01T12:00:00+07:00',
  bodyHash: 'abcd1234',
  minifiedBody: '{"note":""}',
  generatedHeaders: [
    { name: 'X-TIMESTAMP', value: '2026-08-01T12:00:00+07:00' },
    { name: 'Authorization', value: 'Bearer tok123' },
    { name: 'X-SIGNATURE', value: 'deadbeef' },
  ],
  warnings: [{ path: '$.note', message: 'SNAP forbids empty string "" values (sent unchanged)' }],
  signedCurl: "curl 'https://bank.test/v1/pay' -H 'X-SIGNATURE: deadbeef'",
}

const okResponse = {
  status: 200,
  statusText: 'OK',
  proto: 'HTTP/1.1',
  headers: [{ name: 'Content-Type', value: 'application/json' }],
  body: '{"ok":true}',
  bodyEncoding: 'utf8' as const,
  size: 11,
  headersSize: 32,
  truncated: false,
  contentType: 'application/json',
  url: 'https://bank.test/v1/pay',
  redirects: 0,
  timings: { dns: 1, connect: 1, tls: 1, ttfb: 2, download: 1, total: 6 },
}

describe('ResponseViewer SNAP signature trace', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('shows Signature tab only when result.signature is present', () => {
    const plainResult: ExecuteResult = {
      response: okResponse,
      resolvedUrl: 'https://bank.test/v1/pay',
      unresolved: [],
      extracted: [],
    }
    const plainHtml = renderToStaticMarkup(<ResultView result={plainResult} />)
    expect(plainHtml).not.toContain('>Signature<')

    const snapResult: ExecuteResult = {
      ...plainResult,
      signature: sampleTrace,
    }
    const snapHtml = renderToStaticMarkup(<ResultView result={snapResult} />)
    expect(snapHtml).toContain('Signature')
    expect(snapHtml).toContain('>1<')
  })

  it('renders SignatureView on error responses when result.signature is present', () => {
    const errWithSig: ExecuteResult = {
      response: null,
      error: 'connection failed',
      resolvedUrl: 'https://bank.test/v1/pay',
      unresolved: [],
      extracted: [],
      signature: sampleTrace,
    }
    const html = renderToStaticMarkup(<ResultView result={errWithSig} />)
    expect(html).toContain('Request failed')
    expect(html).toContain('connection failed')
    expect(html).toContain(sampleTrace.stringToSign)
    expect(html).toContain('Copy as signed cURL')

    const errNoSig: ExecuteResult = {
      response: null,
      error: 'connection failed',
      resolvedUrl: 'https://bank.test/v1/pay',
      unresolved: [],
      extracted: [],
    }
    const plainErrHtml = renderToStaticMarkup(<ResultView result={errNoSig} />)
    expect(plainErrHtml).not.toContain('Copy as signed cURL')
  })

  it('renders all SignatureView fields including empty minifiedBody and omits symmetric-only fields in asymmetric mode', () => {
    const html = renderToStaticMarkup(<SignatureView sig={sampleTrace} />)
    expect(html).toContain('symmetric')
    expect(html).toContain(sampleTrace.timestamp)
    expect(html).toContain('$.note')
    expect(html).toContain('X-TIMESTAMP')
    expect(html).toContain('Authorization')
    expect(html).toContain('X-SIGNATURE')
    expect(html).toContain('deadbeef')
    expect(html).toContain(sampleTrace.stringToSign)
    expect(html).toContain(sampleTrace.bodyHash!)
    expect(html).toContain('{&quot;note&quot;:&quot;&quot;}')
    expect(html).toContain('Copy as signed cURL')

    const emptyBodyTrace: SignatureTrace = {
      ...sampleTrace,
      minifiedBody: '',
      warnings: undefined,
    }
    const emptyBodyHtml = renderToStaticMarkup(<SignatureView sig={emptyBodyTrace} />)
    expect(emptyBodyHtml).toContain('empty body')

    const asymTrace: SignatureTrace = {
      mode: 'asymmetric',
      timestamp: '2026-08-01T12:00:00+07:00',
      stringToSign: 'client-1|2026-08-01T12:00:00+07:00',
      generatedHeaders: [{ name: 'X-CLIENT-KEY', value: 'client-1' }],
      signedCurl: "curl 'https://bank.test/token'",
    }
    const asymHtml = renderToStaticMarkup(<SignatureView sig={asymTrace} />)
    expect(asymHtml).toContain('asymmetric')
    expect(asymHtml).not.toContain('Body hash')
    expect(asymHtml).not.toContain('Minified body')
  })

  it('passes signature trace into result when reopening a history entry', async () => {
    const storeMap = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => storeMap.get(k) ?? null,
      setItem: (k: string, v: string) => storeMap.set(k, v),
      removeItem: (k: string) => storeMap.delete(k),
    })
    const entry: HistoryEntry = {
      id: 42,
      requestId: null,
      method: 'POST',
      url: 'https://bank.test/v1/pay',
      status: 200,
      durationMs: 12,
      size: 11,
      error: '',
      createdAt: '2026-08-01T05:00:00Z',
      request: {
        method: 'POST',
        url: 'https://bank.test/v1/pay',
        params: [],
        headers: [],
        auth: { type: 'snap', mode: 'symmetric', timestampOffset: '+07:00' },
        body: { mode: 'json', raw: '{"note":""}' },
        options: { timeoutMs: 30000, followRedirects: true, verifySSL: true, proxy: '' },
        extractions: [],
      },
      response: okResponse,
      signature: sampleTrace,
    }
    vi.spyOn(api, 'historyEntry').mockResolvedValueOnce(entry)

    await useApp.getState().openHistory(42)
    expect(useApp.getState().result?.signature).toEqual(sampleTrace)
    expect(useApp.getState().mobilePane).toBe('response')

    vi.spyOn(api, 'historyEntry').mockResolvedValueOnce({ ...entry, id: 43, signature: undefined })
    await useApp.getState().openHistory(43)
    expect(useApp.getState().result?.signature).toBeUndefined()
  })
})
