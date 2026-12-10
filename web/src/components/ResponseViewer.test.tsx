import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { api } from '../api'
import { useApp } from '../store'
import type { ExecuteResult, HistoryEntry, RequestSpec, SignatureTrace } from '../types'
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
}

const sampleSpec: RequestSpec = {
  method: 'POST',
  url: 'https://bank.test/v1/pay',
  params: [],
  headers: [{ key: 'X-PARTNER-ID', value: 'p1', enabled: true }],
  auth: { type: 'snap', mode: 'symmetric', timestampOffset: '+07:00' },
  body: { mode: 'json', raw: '{\n  "note": ""\n}' },
  options: { timeoutMs: 30000, followRedirects: true, verifySSL: true, proxy: '' },
  extractions: [],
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
    const plainHtml = renderToStaticMarkup(<ResultView result={plainResult} spec={sampleSpec} />)
    expect(plainHtml).not.toContain('>Signature<')

    const snapResult: ExecuteResult = {
      ...plainResult,
      signature: sampleTrace,
    }
    const snapHtml = renderToStaticMarkup(<ResultView result={snapResult} spec={sampleSpec} />)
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
    const html = renderToStaticMarkup(<ResultView result={errWithSig} spec={sampleSpec} />)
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
    const plainErrHtml = renderToStaticMarkup(<ResultView result={errNoSig} spec={sampleSpec} />)
    expect(plainErrHtml).not.toContain('Copy as signed cURL')
  })

  it('renders all SignatureView fields including empty minifiedBody and omits symmetric-only fields in asymmetric mode', () => {
    const html = renderToStaticMarkup(<SignatureView sig={sampleTrace} spec={sampleSpec} resolvedUrl="https://bank.test/v1/pay" />)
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
    const emptyBodyHtml = renderToStaticMarkup(<SignatureView sig={emptyBodyTrace} spec={sampleSpec} resolvedUrl="https://bank.test/v1/pay" />)
    expect(emptyBodyHtml).toContain('empty body')

    const asymTrace: SignatureTrace = {
      mode: 'asymmetric',
      timestamp: '2026-08-01T12:00:00+07:00',
      stringToSign: 'client-1|2026-08-01T12:00:00+07:00',
      generatedHeaders: [{ name: 'X-CLIENT-KEY', value: 'client-1' }],
    }
    const asymHtml = renderToStaticMarkup(<SignatureView sig={asymTrace} spec={sampleSpec} resolvedUrl="https://bank.test/token" />)
    expect(asymHtml).toContain('asymmetric')
    expect(asymHtml).not.toContain('Body hash')
    expect(asymHtml).not.toContain('Minified body')
    expect(asymHtml).toContain('Copy as signed cURL')
    const sampleSentHeaders = [
      { name: 'X-PARTNER-ID', value: 'p1' },
      { name: 'X-TIMESTAMP', value: '2026-08-01T12:00:00+07:00' },
      { name: 'Authorization', value: 'Bearer tok123' },
      { name: 'X-SIGNATURE', value: 'deadbeef' },
    ]
    const liveHtml = renderToStaticMarkup(
      <SignatureView sig={sampleTrace} spec={sampleSpec} resolvedUrl="https://bank.test/v1/pay" sentHeaders={sampleSentHeaders} />,
    )
    expect(liveHtml).toContain('Copy as signed cURL')
    expect(liveHtml).not.toContain('variables not resolved')

    const historyHtml = renderToStaticMarkup(
      <SignatureView sig={sampleTrace} spec={sampleSpec} resolvedUrl="https://bank.test/v1/pay" />,
    )
    expect(historyHtml).toContain('Copy as signed cURL')
    expect(historyHtml).toContain('variables not resolved')
    expect(historyHtml).toContain('history doesn&#x27;t store resolved values')

    const liveResultHtml = renderToStaticMarkup(
      <ResultView
        result={{
          response: null,
          error: 'connection failed',
          resolvedUrl: 'https://bank.test/v1/pay',
          unresolved: [],
          extracted: [],
          signature: sampleTrace,
          sentHeaders: sampleSentHeaders,
        }}
        spec={sampleSpec}
      />,
    )
    expect(liveResultHtml).toContain('Copy as signed cURL')
    expect(liveResultHtml).not.toContain('variables not resolved')

    const historyResultHtml = renderToStaticMarkup(
      <ResultView
        result={{
          response: null,
          error: 'connection failed',
          resolvedUrl: 'https://bank.test/v1/pay',
          unresolved: [],
          extracted: [],
          signature: sampleTrace,
        }}
        spec={sampleSpec}
      />,
    )
    expect(historyResultHtml).toContain('Copy as signed cURL')
    expect(historyResultHtml).toContain('variables not resolved')
  })

  it('keeps sentHeaders/sentBody for live send and omits them when reopening a history entry', async () => {
    const storeMap = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => storeMap.get(k) ?? null,
      setItem: (k: string, v: string) => storeMap.set(k, v),
      removeItem: (k: string) => storeMap.delete(k),
    })

    const liveSentHeaders = [
      { name: 'X-EXTERNAL-ID', value: '04829173650192837465' },
      { name: 'X-TIMESTAMP', value: '2026-08-01T12:00:00+07:00' },
      { name: 'Authorization', value: 'Bearer tok123' },
      { name: 'X-SIGNATURE', value: 'deadbeef' },
    ]
    useApp.getState().newRequest({
      ...sampleSpec,
      headers: [{ key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true }],
    })
    vi.spyOn(api, 'execute').mockResolvedValueOnce({
      response: okResponse,
      resolvedUrl: 'https://bank.test/v1/pay',
      unresolved: [],
      extracted: [],
      historyId: 42,
      signature: sampleTrace,
      sentHeaders: liveSentHeaders,
    })
    await useApp.getState().send()
    expect(useApp.getState().result?.sentHeaders).toEqual(liveSentHeaders)
    expect(useApp.getState().resultSpec?.headers[0].value).toBe('{{$randomDigits:20}}')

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
        headers: [{ key: 'X-EXTERNAL-ID', value: '{{$randomDigits:20}}', enabled: true }],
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
    expect(useApp.getState().result?.sentHeaders).toBeUndefined()
    expect(useApp.getState().result?.sentBody).toBeUndefined()
    expect(useApp.getState().resultSpec?.auth.type).toBe('snap')
    expect(useApp.getState().mobilePane).toBe('response')

    vi.spyOn(api, 'historyEntry').mockResolvedValueOnce({ ...entry, id: 43, signature: undefined })
    await useApp.getState().openHistory(43)
    expect(useApp.getState().result?.signature).toBeUndefined()
    expect(useApp.getState().resultSpec?.method).toBe('POST')
  })
})
