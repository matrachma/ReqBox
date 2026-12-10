import { useDeferredValue, useEffect, useMemo, useState } from 'react'
import { AlertTriangle, Check, Copy, Download, Loader2, Radio, Search, Variable, X } from 'lucide-react'
import type { Body, ExecResponse, ExecuteResult, Header, RequestSpec, SignatureTrace } from '../types'
import {
  base64ToBytes,
  bodyKind,
  copyText,
  downloadBlob,
  formatBytes,
  formatMs,
  prettyBody,
  statusClass,
  tryParseJSON,
} from '../lib/format'
import { pathFromKeys, query } from '../lib/jsonpath'
import { buildSignedCurl } from '../lib/snap'
import { formatProxyMeta } from '../lib/spec'
import { promptText, useApp } from '../store'
import JsonTree, { filterJson } from './JsonTree'
import Code from './LazyCode'
import { cx, Empty, Tabs } from './ui'

type Tab = 'body' | 'headers' | 'timing' | 'vars' | 'signature'
type Mode = 'pretty' | 'tree' | 'raw' | 'preview'

export default function ResponseViewer() {
  const result = useApp((s) => s.result)
  const resultSpec = useApp((s) => s.resultSpec)
  const draftSpec = useApp((s) => s.draft.spec)
  const sending = useApp((s) => s.sending)
  const cancel = useApp((s) => s.cancel)

  if (sending)
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 text-muted">
        <Loader2 className="animate-spin" size={28} />
        <span className="text-sm">Sending…</span>
        <button className="btn-outline" onClick={cancel}>
          Cancel
        </button>
      </div>
    )
  if (!result)
    return <Empty icon={<Radio size={36} />} title="No response yet" hint="Enter a URL and tap Send. The response will show up here." />
  return <ResultView result={result} spec={resultSpec ?? draftSpec} />
}

export function ResultView({ result, spec }: { result: ExecuteResult; spec?: RequestSpec }) {
  const [tab, setTab] = useState<Tab>('body')
  const r = result.response
  useEffect(() => {
    if (tab === 'vars' && !result.extracted.length) setTab('body')
    if (tab === 'signature' && !result.signature) setTab('body')
  }, [result, tab])

  if (!r)
    return (
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <div className="p-4">
          <div className="rounded-xl border border-err-border bg-err-bg p-4">
            <div className="mb-1 flex items-center gap-2 font-semibold text-err-title">
              <AlertTriangle size={18} /> Request failed
            </div>
            <p className="mono text-sm break-words text-err-fg">{result.error}</p>
            {result.resolvedUrl && <p className="mono mt-3 text-xs break-all text-muted">{result.resolvedUrl}</p>}
            {result.proxy && <p className="mono mt-1 text-xs text-muted">Proxy: {formatProxyMeta(result.proxy)}</p>}
          </div>
          <Unresolved names={result.unresolved} />
        </div>
        {result.signature && (
          <div className="border-t border-line">
            <SignatureView
              sig={result.signature}
              spec={spec}
              resolvedUrl={result.resolvedUrl}
              sentHeaders={result.sentHeaders}
              sentBody={result.sentBody}
              embedded
            />
          </div>
        )}
      </div>
    )

  const tabs: { id: Tab; label: string; badge?: number }[] = [
    { id: 'body', label: 'Body' },
    { id: 'headers', label: 'Headers', badge: r.headers.length },
    { id: 'timing', label: 'Timing' },
  ]
  if (result.extracted.length) tabs.push({ id: 'vars', label: 'Variables', badge: result.extracted.filter((x) => x.ok).length })
  if (result.signature) tabs.push({ id: 'signature', label: 'Signature', badge: result.signature.warnings?.length })

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <StatusBar r={r} proxy={result.proxy} />
      <Unresolved names={result.unresolved} />
      <Tabs tabs={tabs} value={tab} onChange={setTab} className="border-b border-line px-2 py-1.5" />
      <div className="flex min-h-0 flex-1 flex-col">
        {tab === 'body' && <BodyView r={r} />}
        {tab === 'headers' && <HeadersView r={r} />}
        {tab === 'timing' && <TimingView r={r} proxy={result.proxy} />}
        {tab === 'vars' && <VarsView result={result} />}
        {tab === 'signature' && result.signature && (
          <SignatureView
            sig={result.signature}
            spec={spec}
            resolvedUrl={result.resolvedUrl}
            sentHeaders={result.sentHeaders}
            sentBody={result.sentBody}
          />
        )}
      </div>
    </div>
  )
}

function Unresolved({ names }: { names: string[] }) {
  if (!names.length) return null
  return (
    <div className="mx-3 mt-2 flex items-start gap-2 rounded-lg border border-warn-border bg-warn-bg px-3 py-2 text-xs text-warn-fg">
      <AlertTriangle size={14} className="mt-0.5 shrink-0" />
      <span>
        Unresolved variables: <span className="mono">{names.map((n) => `{{${n}}}`).join(' ')}</span>
      </span>
    </div>
  )
}

function StatusBar({ r, proxy }: { r: ExecResponse; proxy?: string }) {
  const proxyLabel = formatProxyMeta(proxy)
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-3 py-2 text-sm">
      <span className={cx('mono font-bold', statusClass(r.status))}>
        {r.status} {r.statusText}
      </span>
      <span className="mono text-muted">{formatMs(r.timings.total)}</span>
      <span className="mono text-muted">{formatBytes(r.size)}</span>
      {proxyLabel && (
        <span className="mono rounded-full border border-line bg-panel-2 px-2 py-0.5 text-xs text-muted">{proxyLabel}</span>
      )}
      {r.truncated && <span className="text-xs text-warn">truncated</span>}
    </div>
  )
}

function CopyButton({ text, label = 'Copy' }: { text: string; label?: string }) {
  const [done, setDone] = useState(false)
  return (
    <button
      className="btn-ghost"
      aria-label={label}
      title={label}
      onClick={async () => {
        if (await copyText(text)) {
          setDone(true)
          setTimeout(() => setDone(false), 1200)
        }
      }}
    >
      {done ? <Check size={16} className="text-ok" /> : <Copy size={16} />}
    </button>
  )
}

const RAW_LIMIT = 300_000

function BodyView({ r }: { r: ExecResponse }) {
  const kind = useMemo(() => bodyKind(r.contentType, r.body, r.bodyEncoding), [r])
  const parsed = useMemo(() => (kind === 'json' ? tryParseJSON(r.body) : undefined), [kind, r.body])
  const [mode, setMode] = useState<Mode>(kind === 'json' ? 'tree' : kind === 'image' ? 'preview' : 'pretty')
  const [filter, setFilter] = useState('')
  const q = useDeferredValue(filter.trim())
  const [selected, setSelected] = useState<(string | number)[] | null>(null)
  const [showAll, setShowAll] = useState(false)
  const updateSpec = useApp((s) => s.updateSpec)
  const toast = useApp((s) => s.toast)

  useEffect(() => {
    setMode(kind === 'json' ? 'tree' : kind === 'image' ? 'preview' : 'pretty')
    setSelected(null)
  }, [kind, r])

  // Apply JSONPath (q starts with $) or text filter.
  const filtered = useMemo((): { data?: unknown; text?: string; error?: string } => {
    if (kind === 'json' && parsed !== undefined) {
      if (!q) return { data: parsed }
      if (q.startsWith('$')) {
        try {
          const res = query(parsed, q)
          return { data: res.length === 1 ? res[0] : res }
        } catch (e) {
          return { data: parsed, error: (e as Error).message }
        }
      }
      return { data: filterJson(parsed, q) ?? {} }
    }
    if (!q || r.bodyEncoding !== 'utf8') return { text: r.body }
    const lines = r.body.split('\n').filter((l) => l.toLowerCase().includes(q.toLowerCase()))
    return { text: lines.join('\n') }
  }, [kind, parsed, q, r])

  const pretty = useMemo(() => {
    if (filtered.data !== undefined) return JSON.stringify(filtered.data, null, 2)
    if (mode === 'pretty') return prettyBody(kind, filtered.text ?? '')
    return filtered.text ?? ''
  }, [filtered, kind, mode])

  const modes: { id: Mode; label: string }[] = []
  if (kind === 'json') modes.push({ id: 'tree', label: 'Tree' })
  if (kind !== 'image' && kind !== 'binary') modes.push({ id: 'pretty', label: 'Pretty' }, { id: 'raw', label: 'Raw' })
  if (kind === 'html' || kind === 'image') modes.push({ id: 'preview', label: 'Preview' })

  const download = () => {
    const ext = { json: 'json', xml: 'xml', html: 'html', text: 'txt', image: r.contentType.split('/')[1]?.split(';')[0] || 'bin', binary: 'bin' }[kind]
    const data = r.bodyEncoding === 'base64' ? base64ToBytes(r.body) : r.body
    downloadBlob(data, `response.${ext}`, r.contentType || 'application/octet-stream')
  }

  const addExtraction = async () => {
    if (!selected) return
    const last = [...selected].reverse().find((k) => typeof k === 'string') as string | undefined
    const variable = await promptText('Save value to variable', (last ?? 'value').replace(/[^\w.-]/g, '_'))
    if (!variable) return
    const path = pathFromKeys(selected)
    updateSpec((s) => ({ ...s, extractions: [...s.extractions, { source: 'body', path, variable, enabled: true }] }))
    toast(`Extraction rule added: ${path} → {{${variable}}}`, 'success')
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 px-2 py-1.5">
        <Tabs tabs={modes} value={mode} onChange={setMode} className="min-w-0 flex-1" />
        {r.bodyEncoding === 'utf8' && <CopyButton text={r.body} label="Copy body" />}
        <button className="btn-ghost" onClick={download} aria-label="Download body" title="Download">
          <Download size={16} />
        </button>
      </div>
      {kind !== 'image' && kind !== 'binary' && mode !== 'preview' && (
        <div className="px-3 pb-2">
          <div className="relative">
            <Search size={15} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted" />
            <input
              className="field-sm mono pr-9 pl-9"
              placeholder={kind === 'json' ? 'Filter text or $.json.path' : 'Filter lines'}
              value={filter}
              autoCapitalize="off"
              spellCheck={false}
              onChange={(e) => setFilter(e.target.value)}
            />
            {filter && (
              <button className="absolute top-1/2 right-1 -translate-y-1/2 p-2 text-muted" onClick={() => setFilter('')} aria-label="Clear filter">
                <X size={15} />
              </button>
            )}
          </div>
          {filtered.error && <p className="mt-1 text-xs text-warn">{filtered.error}</p>}
        </div>
      )}
      {mode === 'tree' && selected && (
        <div className="mx-3 mb-2 flex items-center gap-1 rounded-lg border border-line bg-panel-2 py-0.5 pl-3 text-xs">
          <span className="mono min-w-0 flex-1 truncate">{pathFromKeys(selected)}</span>
          <CopyButton text={pathFromKeys(selected)} label="Copy path" />
          <button className="btn-ghost text-accent" onClick={addExtraction} title="Extract to variable">
            <Variable size={16} /> <span className="hidden sm:inline">Extract</span>
          </button>
          <button className="btn-ghost" onClick={() => setSelected(null)} aria-label="Clear selection">
            <X size={15} />
          </button>
        </div>
      )}
      <div className="min-h-0 flex-1 overflow-auto">
        {mode === 'tree' && filtered.data !== undefined && (
          <div className="px-2 pb-4">
            <JsonTree key={q} data={filtered.data} expandAll={!!q} selected={selected} onSelect={setSelected} />
          </div>
        )}
        {mode === 'pretty' && <Code value={pretty} language={kind === 'json' ? 'json' : kind === 'xml' ? 'xml' : kind === 'html' ? 'html' : 'text'} readOnly className="h-full min-h-40" />}
        {mode === 'raw' && (
          <div className="p-3">
            <pre className="mono text-[13px] break-all whitespace-pre-wrap">
              {showAll ? (filtered.text ?? r.body) : (filtered.text ?? r.body).slice(0, RAW_LIMIT)}
            </pre>
            {!showAll && (filtered.text ?? r.body).length > RAW_LIMIT && (
              <button className="btn-outline mt-2" onClick={() => setShowAll(true)}>
                Show all ({formatBytes((filtered.text ?? r.body).length)})
              </button>
            )}
          </div>
        )}
        {mode === 'preview' && kind === 'image' && (
          <div className="flex justify-center p-4">
            <img src={`data:${r.contentType.split(';')[0]};base64,${r.body}`} alt="Response" className="max-w-full rounded border border-line" />
          </div>
        )}
        {mode === 'preview' && kind === 'html' && (
          <iframe title="HTML preview" sandbox="" srcDoc={r.body} className="h-full min-h-96 w-full bg-white" />
        )}
        {kind === 'binary' && (
          <Empty title="Binary response" hint={`${r.contentType || 'unknown type'} · ${formatBytes(r.size)}. Use download to save it.`} />
        )}
      </div>
    </div>
  )
}

function HeadersView({ r }: { r: ExecResponse }) {
  return (
    <div className="min-h-0 flex-1 overflow-auto">
      <table className="w-full text-[13px]">
        <tbody>
          {r.headers.map((h, i) => (
            <tr key={i} className="border-b border-line/60 align-top">
              <td className="mono w-2/5 py-2 pr-2 pl-3 break-all text-syn-key">{h.name}</td>
              <td className="mono py-2 pr-3 break-all">{h.value}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="flex justify-end p-2">
        <CopyButton text={r.headers.map((h) => `${h.name}: ${h.value}`).join('\n')} label="Copy all headers" />
      </div>
    </div>
  )
}

function TimingView({ r, proxy }: { r: ExecResponse; proxy?: string }) {
  const t = r.timings
  const phases = [
    { label: 'DNS lookup', v: t.dns, color: 'bg-sky-500' },
    { label: 'TCP connect', v: t.connect, color: 'bg-violet-500' },
    { label: 'TLS handshake', v: t.tls, color: 'bg-pink-500' },
    { label: 'Waiting (TTFB)', v: t.ttfb, color: 'bg-amber-500' },
    { label: 'Download', v: t.download, color: 'bg-emerald-500' },
  ]
  const total = Math.max(t.total, 0.001)
  let offset = 0
  const proxyLabel = formatProxyMeta(proxy)
  const facts: [string, string][] = [
    ['Total', formatMs(t.total)],
    ['Body size', formatBytes(r.size)],
    ['Headers size', formatBytes(r.headersSize)],
    ['Protocol', r.proto],
    ...(proxyLabel ? ([['Proxy', proxyLabel]] as [string, string][]) : []),
    ...(r.tlsVersion ? ([['TLS', r.tlsVersion]] as [string, string][]) : []),
    ...(r.remoteAddr ? ([['Remote address', r.remoteAddr]] as [string, string][]) : []),
    ['Redirects', String(r.redirects)],
    ['Final URL', r.url],
  ]
  return (
    <div className="min-h-0 flex-1 overflow-auto p-3">
      <div className="flex flex-col gap-3">
        {phases.map((p) => {
          const left = (offset / total) * 100
          const width = Math.max((p.v / total) * 100, p.v > 0 ? 1 : 0)
          offset += p.v
          return (
            <div key={p.label}>
              <div className="mb-1 flex justify-between text-xs">
                <span className="text-muted">{p.label}</span>
                <span className="mono">{p.v > 0 ? formatMs(p.v) : '—'}</span>
              </div>
              <div className="relative h-2 rounded bg-panel-2">
                <div className={cx('absolute h-2 rounded', p.color)} style={{ left: `${Math.min(left, 99)}%`, width: `${width}%` }} />
              </div>
            </div>
          )
        })}
      </div>
      <dl className="mt-6 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
        {facts.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted">{k}</dt>
            <dd className="mono break-all">{v}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

function VarsView({ result }: { result: ExecuteResult }) {
  const envs = useApp((s) => s.envs)
  const env = envs.find((e) => e.id === result.extractEnvironmentId)
  return (
    <div className="min-h-0 flex-1 overflow-auto p-3">
      {result.extractError && <p className="mb-3 text-sm text-warn">{result.extractError}</p>}
      {env && <p className="mb-3 text-xs text-muted">Saved to environment “{env.name}”.</p>}
      <div className="flex flex-col gap-2">
        {result.extracted.map((x, i) => (
          <div key={i} className="rounded-lg border border-line bg-panel-2 p-3 text-sm">
            <div className="flex items-center gap-2">
              {x.ok ? <Check size={14} className="text-ok" /> : <X size={14} className="text-danger" />}
              <span className="mono text-accent">{`{{${x.variable}}}`}</span>
              <span className="mono truncate text-xs text-muted">{x.source === 'status' ? 'status' : x.path}</span>
            </div>
            <div className="mono mt-1 text-xs break-all">{x.ok ? x.value : x.error}</div>
          </div>
        ))}
      </div>
    </div>
  )
}

export function SignatureView({
  sig,
  spec,
  resolvedUrl,
  sentHeaders,
  sentBody,
  embedded = false,
}: {
  sig: SignatureTrace
  spec?: RequestSpec
  resolvedUrl?: string
  sentHeaders?: Header[]
  sentBody?: Body
  embedded?: boolean
}) {
  const [curlCopied, setCurlCopied] = useState(false)
  const warnings = sig.warnings ?? []
  const targetUrl = resolvedUrl || spec?.url || ''
  const fromHistory = sentHeaders === undefined
  const signedCurl = useMemo(() => {
    if (!targetUrl) return ''
    return buildSignedCurl({
      method: spec?.method || 'GET',
      url: targetUrl,
      headers: spec?.headers ?? [],
      sentHeaders,
      body: sentBody ?? spec?.body,
      signature: sig,
    })
  }, [sig, spec, targetUrl, sentHeaders, sentBody])

  const copyCurl = async () => {
    if (!signedCurl) return
    if (await copyText(signedCurl)) {
      setCurlCopied(true)
      setTimeout(() => setCurlCopied(false), 1200)
    }
  }

  return (
    <div className={cx('flex flex-col gap-4 p-3', !embedded && 'min-h-0 flex-1 overflow-auto')}>
      <div className="flex flex-col gap-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="mono rounded-full border border-line bg-panel-2 px-2.5 py-0.5 text-xs font-medium">{sig.mode}</span>
            <span className="mono text-xs break-all text-muted">{sig.timestamp}</span>
          </div>
          {signedCurl && (
            <button type="button" className="btn-outline text-xs" onClick={copyCurl}>
              {curlCopied ? <Check size={14} className="text-ok" /> : <Copy size={14} />}
              <span>{curlCopied ? 'Copied cURL' : 'Copy as signed cURL'}</span>
            </button>
          )}
        </div>
        {signedCurl && fromHistory && (
          <p className="text-xs text-muted">
            Signed cURL: variables not resolved (history doesn&apos;t store resolved values).
          </p>
        )}
      </div>

      {warnings.length > 0 && (
        <div className="rounded-lg border border-warn-border bg-warn-bg p-3 text-xs text-warn-fg">
          <div className="mb-2 flex items-center gap-1.5 font-semibold">
            <AlertTriangle size={14} className="shrink-0 text-warn" />
            <span>
              {warnings.length} SNAP payload {warnings.length === 1 ? 'warning' : 'warnings'}
            </span>
          </div>
          <ul className="flex flex-col gap-1.5">
            {warnings.map((w, i) => (
              <li key={i} className="flex flex-col gap-0.5">
                <span className="mono font-medium break-all">{w.path}</span>
                <span className="break-words opacity-90">{w.message}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      <div>
        <div className="mb-1 flex items-center justify-between gap-2">
          <span className="text-xs font-medium tracking-wide text-muted uppercase">Generated headers</span>
          {sig.generatedHeaders.length > 0 && (
            <CopyButton text={sig.generatedHeaders.map((h) => `${h.name}: ${h.value}`).join('\n')} label="Copy generated headers" />
          )}
        </div>
        <div className="divide-y divide-line/60 rounded-lg border border-line bg-panel-2">
          {sig.generatedHeaders.map((h, i) => (
            <div key={i} className="flex items-start gap-2 px-3 py-2">
              <div className="flex min-w-0 flex-1 flex-col gap-0.5 sm:grid sm:grid-cols-[130px_minmax(0,1fr)] sm:gap-2">
                <span className="mono text-xs break-all text-syn-key">{h.name}</span>
                <span className="mono text-xs break-all">{h.value}</span>
              </div>
              <CopyButton text={h.value} label={`Copy ${h.name}`} />
            </div>
          ))}
        </div>
      </div>

      <TraceField label="String to sign" value={sig.stringToSign} copyLabel="Copy string to sign" />

      {sig.bodyHash && <TraceField label="Body hash (SHA-256)" value={sig.bodyHash} copyLabel="Copy body hash" />}

      {sig.minifiedBody !== undefined && (
        <TraceField label="Minified body" value={sig.minifiedBody} copyLabel="Copy minified body" emptyText="(empty body)" />
      )}
    </div>
  )
}

function TraceField({
  label,
  value,
  copyLabel,
  emptyText,
}: {
  label: string
  value: string
  copyLabel: string
  emptyText?: string
}) {
  const isEmpty = value === '' && emptyText !== undefined
  return (
    <div>
      <div className="mb-1 flex items-center justify-between gap-2">
        <span className="text-xs font-medium tracking-wide text-muted uppercase">{label}</span>
        {!isEmpty && <CopyButton text={value} label={copyLabel} />}
      </div>
      {isEmpty ? (
        <div className="mono rounded-lg border border-line bg-panel-2 p-2.5 text-xs text-muted">{emptyText}</div>
      ) : (
        <pre className="mono rounded-lg border border-line bg-panel-2 p-2.5 text-xs break-all whitespace-pre-wrap">{value}</pre>
      )}
    </div>
  )
}
