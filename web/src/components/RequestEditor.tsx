import { useState } from 'react'
import { Code2, Eye, EyeOff, FilePlus2, Paperclip, Plus, Save, Trash2, Wand2 } from 'lucide-react'
import type { Auth, BodyMode, Extraction, MultipartField, RequestSpec } from '../types'
import { setQuery } from '../lib/url'
import { describeRequestProxy, inheritProxyLabel } from '../lib/spec'
import { tryParseJSON } from '../lib/format'
import { appendSnapTemplateHeaders, isOverriddenBySnap } from '../lib/snap'
import { isDirty, useApp } from '../store'
import KeyValueEditor from './KeyValueEditor'
import Code from './LazyCode'
import { Checkbox, cx, Tabs, Toggle } from './ui'

type Tab = 'params' | 'headers' | 'auth' | 'body' | 'extract' | 'settings'

export default function RequestEditor() {
  const [tab, setTab] = useState<Tab>('params')
  const spec = useApp((s) => s.draft.spec)

  const count = (xs: { enabled: boolean }[]) => xs.filter((x) => x.enabled).length
  const tabs: { id: Tab; label: string; badge?: number | string }[] = [
    { id: 'params', label: 'Params', badge: count(spec.params) },
    { id: 'headers', label: 'Headers', badge: count(spec.headers) },
    { id: 'auth', label: 'Auth', badge: spec.auth.type !== 'none' ? '•' : undefined },
    { id: 'body', label: 'Body', badge: spec.body.mode !== 'none' ? '•' : undefined },
    { id: 'extract', label: 'Extract', badge: count(spec.extractions) },
    { id: 'settings', label: 'Settings' },
  ]

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <RequestTitle />
      <Tabs tabs={tabs} value={tab} onChange={setTab} className="border-b border-line px-2 py-1.5" />
      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        {tab === 'params' && <ParamsTab />}
        {tab === 'headers' && <HeadersTab />}
        {tab === 'auth' && <AuthTab />}
        {tab === 'body' && <BodyTab />}
        {tab === 'extract' && <ExtractTab />}
        {tab === 'settings' && <SettingsTab />}
      </div>
    </div>
  )
}

function RequestTitle() {
  const draft = useApp((s) => s.draft)
  const setName = useApp((s) => s.setName)
  const save = useApp((s) => s.save)
  const setDialog = useApp((s) => s.setDialog)
  const newRequest = useApp((s) => s.newRequest)
  const dirty = isDirty(draft)
  return (
    <div className="flex items-center gap-1 border-b border-line px-2 py-1">
      <input
        aria-label="Request name"
        className="min-h-11 min-w-0 flex-1 rounded-md bg-transparent px-2 text-sm font-medium outline-none focus:bg-panel-2"
        value={draft.name}
        onChange={(e) => setName(e.target.value)}
      />
      {dirty && <span className="h-2 w-2 shrink-0 rounded-full bg-accent" title="Unsaved changes" />}
      <button className="btn-ghost" onClick={() => newRequest()} title="New request" aria-label="New request">
        <FilePlus2 size={18} />
      </button>
      <button className="btn-ghost" onClick={() => setDialog('export', true)} title="Generate code" aria-label="Generate code">
        <Code2 size={18} />
      </button>
      <button
        className={cx('btn-ghost', dirty && 'text-accent')}
        onClick={() => void save()}
        title={draft.id ? 'Save' : 'Save to collection'}
        aria-label="Save"
      >
        <Save size={18} />
      </button>
    </div>
  )
}

function useSpec(): [RequestSpec, (fn: (s: RequestSpec) => RequestSpec) => void] {
  return [useApp((s) => s.draft.spec), useApp((s) => s.updateSpec)]
}

function ParamsTab() {
  const [spec, update] = useSpec()
  return (
    <>
      <p className="mb-3 text-xs text-muted">Query parameters stay in sync with the URL.</p>
      <KeyValueEditor
        items={spec.params}
        addLabel="Add param"
        onChange={(params) => update((s) => ({ ...s, params, url: setQuery(s.url, params) }))}
      />
    </>
  )
}

function HeadersTab() {
  const [spec, update] = useSpec()
  return (
    <KeyValueEditor
      items={spec.headers}
      keyPlaceholder="Header"
      keyList="dl-header-names"
      valueList="dl-header-values"
      addLabel="Add header"
      rowNotice={(h) => (h.enabled && isOverriddenBySnap(h.key, spec.auth) ? 'overridden by SNAP' : null)}
      onChange={(headers) => update((s) => ({ ...s, headers }))}
    />
  )
}

function SecretInput({
  id,
  value,
  onChange,
  placeholder,
}: {
  id?: string
  value: string
  onChange: (v: string) => void
  placeholder?: string
}) {
  const [show, setShow] = useState(false)
  return (
    <div className="flex gap-1">
      <input
        id={id}
        className="field mono min-w-0 flex-1"
        type={show ? 'text' : 'password'}
        value={value}
        placeholder={placeholder}
        autoComplete="off"
        autoCapitalize="off"
        spellCheck={false}
        onChange={(e) => onChange(e.target.value)}
      />
      <button type="button" className="btn-ghost shrink-0" onClick={() => setShow(!show)} aria-label={show ? 'Hide' : 'Show'}>
        {show ? <EyeOff size={18} /> : <Eye size={18} />}
      </button>
    </div>
  )
}

function AuthTab() {
  const [spec, update] = useSpec()
  const auth = spec.auth
  const set = (patch: Partial<Auth>) => update((s) => ({ ...s, auth: { ...s.auth, ...patch } }))
  const types: { id: Auth['type']; label: string }[] = [
    { id: 'none', label: 'None' },
    { id: 'bearer', label: 'Bearer' },
    { id: 'basic', label: 'Basic' },
    { id: 'apikey', label: 'API Key' },
    { id: 'snap', label: 'SNAP' },
  ]
  const selectType = (type: Auth['type']) => {
    if (type === 'snap') {
      update((s) => ({
        ...s,
        headers: s.auth.type === 'snap' ? s.headers : appendSnapTemplateHeaders(s.headers),
        auth: {
          ...s.auth,
          type,
          mode: s.auth.mode?.trim() ? s.auth.mode : 'symmetric',
          timestampOffset: s.auth.timestampOffset?.trim() ? s.auth.timestampOffset : '+07:00',
        },
      }))
    } else {
      set({ type })
    }
  }
  const snapMode = auth.mode ?? 'symmetric'

  return (
    <div className="flex flex-col gap-4">
      <Tabs tabs={types} value={auth.type} onChange={selectType} />
      {auth.type === 'none' && <p className="text-sm text-muted">No authentication. Headers you add manually are still sent.</p>}
      {auth.type === 'bearer' && (
        <div>
          <label className="label">Token</label>
          <SecretInput value={auth.token ?? ''} onChange={(token) => set({ token })} placeholder="{{token}}" />
        </div>
      )}
      {auth.type === 'basic' && (
        <>
          <div>
            <label className="label">Username</label>
            <input className="field mono" value={auth.username ?? ''} autoCapitalize="off" onChange={(e) => set({ username: e.target.value })} />
          </div>
          <div>
            <label className="label">Password</label>
            <SecretInput value={auth.password ?? ''} onChange={(password) => set({ password })} />
          </div>
        </>
      )}
      {auth.type === 'apikey' && (
        <>
          <div>
            <label className="label">Key</label>
            <input className="field mono" value={auth.key ?? ''} placeholder="X-API-Key" autoCapitalize="off" onChange={(e) => set({ key: e.target.value })} />
          </div>
          <div>
            <label className="label">Value</label>
            <SecretInput value={auth.value ?? ''} onChange={(value) => set({ value })} placeholder="{{apiKey}}" />
          </div>
          <div>
            <label className="label">Add to</label>
            <Tabs
              tabs={[
                { id: 'header', label: 'Header' },
                { id: 'query', label: 'Query params' },
              ]}
              value={auth.in ?? 'header'}
              onChange={(v) => set({ in: v })}
            />
          </div>
        </>
      )}
      {auth.type === 'snap' && (
        <>
          <div>
            <label className="label">Mode</label>
            <Tabs
              tabs={[
                { id: 'symmetric', label: 'Symmetric' },
                { id: 'asymmetric', label: 'Asymmetric' },
              ]}
              value={snapMode}
              onChange={(mode) => set({ mode })}
            />
          </div>
          {snapMode === 'asymmetric' ? (
            <>
              <div>
                <label className="label" htmlFor="snap-client-id">
                  Client ID
                </label>
                <input
                  id="snap-client-id"
                  className="field mono"
                  value={auth.clientId ?? ''}
                  placeholder="{{clientId}}"
                  autoCapitalize="off"
                  autoCorrect="off"
                  spellCheck={false}
                  onChange={(e) => set({ clientId: e.target.value })}
                />
                <p className="mt-1 text-xs text-muted">
                  Sent in <span className="mono text-fg">X-CLIENT-KEY</span> and signed as{' '}
                  <span className="mono text-fg">clientId|X-TIMESTAMP</span>.
                </p>
              </div>
              <div>
                <label className="label" htmlFor="snap-private-key">
                  Private key
                </label>
                <SecretInput
                  id="snap-private-key"
                  value={auth.privateKey ?? ''}
                  onChange={(privateKey) => set({ privateKey })}
                  placeholder="{{privateKey}}"
                />
                <p className="mt-1 text-xs text-muted">
                  Store in a secret environment variable, e.g. <span className="mono text-fg">{'{{privateKey}}'}</span>. Accepts bare base64, PEM PKCS#8, or PEM PKCS#1 (whitespace and header lines are stripped).
                </p>
              </div>
            </>
          ) : (
            <>
              <div>
                <label className="label" htmlFor="snap-client-secret">
                  Client secret
                </label>
                <SecretInput
                  id="snap-client-secret"
                  value={auth.clientSecret ?? ''}
                  onChange={(clientSecret) => set({ clientSecret })}
                  placeholder="{{clientSecret}}"
                />
                <p className="mt-1 text-xs text-muted">
                  Store in a secret environment variable, e.g. <span className="mono text-fg">{'{{clientSecret}}'}</span>.
                </p>
              </div>
              <div>
                <label className="label" htmlFor="snap-access-token">
                  Access token
                </label>
                <SecretInput
                  id="snap-access-token"
                  value={auth.accessToken ?? ''}
                  onChange={(accessToken) => set({ accessToken })}
                  placeholder="{{accessToken}}"
                />
              </div>
            </>
          )}
          <div>
            <label className="label" htmlFor="snap-ts-offset">
              Timestamp offset
            </label>
            <input
              id="snap-ts-offset"
              className="field mono"
              value={auth.timestampOffset ?? '+07:00'}
              placeholder="+07:00"
              autoCapitalize="off"
              autoCorrect="off"
              spellCheck={false}
              onChange={(e) => set({ timestampOffset: e.target.value })}
            />
            <p className="mt-1 text-xs text-muted">UTC offset for X-TIMESTAMP (default +07:00).</p>
          </div>
        </>
      )}
    </div>
  )
}

const RAW_TYPES = ['text/plain', 'application/xml', 'text/xml', 'text/html', 'application/javascript', 'text/csv', 'application/x-yaml']

function BodyTab() {
  const [spec, update] = useSpec()
  const body = spec.body
  const setBody = (patch: Partial<RequestSpec['body']>) => update((s) => ({ ...s, body: { ...s.body, ...patch } }))
  const modes: { id: BodyMode; label: string }[] = [
    { id: 'none', label: 'None' },
    { id: 'json', label: 'JSON' },
    { id: 'form', label: 'Form URL' },
    { id: 'multipart', label: 'Multipart' },
    { id: 'raw', label: 'Raw' },
  ]
  const lang = body.mode === 'json' ? 'json' : body.contentType?.includes('xml') ? 'xml' : body.contentType?.includes('html') ? 'html' : 'text'
  const canFormat = body.mode === 'json' && tryParseJSON(body.raw ?? '') !== undefined

  return (
    <div className="flex flex-col gap-3">
      <Tabs tabs={modes} value={body.mode} onChange={(mode) => setBody({ mode })} />
      {body.mode === 'none' && <p className="text-sm text-muted">This request has no body.</p>}
      {(body.mode === 'json' || body.mode === 'raw') && (
        <>
          <div className="flex items-center gap-2">
            {body.mode === 'raw' && (
              <select
                className="field-sm mono flex-1"
                value={body.contentType || 'text/plain'}
                onChange={(e) => setBody({ contentType: e.target.value })}
                aria-label="Content type"
              >
                {RAW_TYPES.map((t) => (
                  <option key={t}>{t}</option>
                ))}
              </select>
            )}
            {body.mode === 'json' && (
              <button
                className="btn-outline ml-auto"
                disabled={!canFormat}
                onClick={() => setBody({ raw: JSON.stringify(JSON.parse(body.raw ?? ''), null, 2) })}
              >
                <Wand2 size={16} /> Format
              </button>
            )}
          </div>
          <Code
            value={body.raw ?? ''}
            onChange={(raw) => setBody({ raw })}
            language={lang}
            className="h-[45dvh] min-h-48 overflow-hidden rounded-lg border border-line lg:h-[50vh]"
            placeholder="Request body"
          />
        </>
      )}
      {body.mode === 'form' && (
        <KeyValueEditor items={body.form ?? []} addLabel="Add field" onChange={(form) => setBody({ form })} />
      )}
      {body.mode === 'multipart' && (
        <MultipartEditor fields={body.multipart ?? []} onChange={(multipart) => setBody({ multipart })} />
      )}
    </div>
  )
}

function MultipartEditor({ fields, onChange }: { fields: MultipartField[]; onChange: (f: MultipartField[]) => void }) {
  const toast = useApp((s) => s.toast)
  const update = (i: number, patch: Partial<MultipartField>) => onChange(fields.map((f, j) => (j === i ? { ...f, ...patch } : f)))
  const pickFile = (i: number, file: File | undefined) => {
    if (!file) return
    if (file.size > 25 * 1024 * 1024) {
      toast('Files over 25 MB are not supported', 'error')
      return
    }
    const reader = new FileReader()
    reader.onload = () => {
      const res = String(reader.result)
      update(i, { value: res.slice(res.indexOf(',') + 1), fileName: file.name, contentType: file.type || 'application/octet-stream' })
    }
    reader.readAsDataURL(file)
  }
  return (
    <div className="flex flex-col gap-2">
      {fields.map((f, i) => (
        <div key={i} className="flex items-start gap-1 rounded-lg border border-line/60 bg-panel/60 p-1">
          <Checkbox checked={f.enabled} onChange={(enabled) => update(i, { enabled })} />
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <div className="flex gap-1">
              <input className="field-sm mono flex-1" placeholder="Key" value={f.key} autoCapitalize="off" onChange={(e) => update(i, { key: e.target.value })} />
              <select
                className="field-sm w-20"
                value={f.type}
                onChange={(e) => update(i, { type: e.target.value as 'text' | 'file', value: '', fileName: undefined })}
                aria-label="Field type"
              >
                <option value="text">Text</option>
                <option value="file">File</option>
              </select>
            </div>
            {f.type === 'text' ? (
              <input className="field-sm mono" placeholder="Value" value={f.value} autoCapitalize="off" onChange={(e) => update(i, { value: e.target.value })} />
            ) : (
              <label className="field-sm flex cursor-pointer items-center gap-2 text-sm">
                <Paperclip size={14} className="shrink-0 text-muted" />
                <span className={cx('truncate', !f.value && 'text-muted')}>
                  {f.fileName ? `${f.fileName}${f.value ? '' : ' (re-attach file)'}` : 'Choose file…'}
                </span>
                <input type="file" className="hidden" onChange={(e) => pickFile(i, e.target.files?.[0])} />
              </label>
            )}
          </div>
          <button className="btn-ghost text-muted hover:text-danger" onClick={() => onChange(fields.filter((_, j) => j !== i))} aria-label="Remove">
            <Trash2 size={16} />
          </button>
        </div>
      ))}
      <button className="btn-outline self-start" onClick={() => onChange([...fields, { key: '', value: '', type: 'text', enabled: true }])}>
        <Plus size={16} /> Add field
      </button>
    </div>
  )
}

function ExtractTab() {
  const [spec, update] = useSpec()
  const rules = spec.extractions
  const set = (extractions: Extraction[]) => update((s) => ({ ...s, extractions }))
  const patch = (i: number, p: Partial<Extraction>) => set(rules.map((r, j) => (j === i ? { ...r, ...p } : r)))
  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-muted">
        After each response, copy values into the active environment, e.g. <span className="mono text-fg">$.access_token</span> →{' '}
        <span className="mono text-accent">{'{{token}}'}</span>. Tip: tap a key in the JSON tree to add a rule.
      </p>
      {rules.map((r, i) => (
        <div key={i} className="flex items-start gap-1 rounded-lg border border-line/60 bg-panel/60 p-1">
          <Checkbox checked={r.enabled} onChange={(enabled) => patch(i, { enabled })} />
          <div className="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row">
            <select className="field-sm sm:w-28" value={r.source} onChange={(e) => patch(i, { source: e.target.value as Extraction['source'] })} aria-label="Source">
              <option value="body">Body</option>
              <option value="header">Header</option>
              <option value="status">Status</option>
            </select>
            {r.source !== 'status' && (
              <input
                className="field-sm mono flex-1"
                placeholder={r.source === 'body' ? '$.data.token' : 'X-Request-Id'}
                value={r.path}
                autoCapitalize="off"
                spellCheck={false}
                onChange={(e) => patch(i, { path: e.target.value })}
              />
            )}
            <div className="flex items-center gap-1 sm:w-40">
              <span className="text-muted">→</span>
              <input
                className="field-sm mono flex-1"
                placeholder="variable"
                value={r.variable}
                autoCapitalize="off"
                spellCheck={false}
                onChange={(e) => patch(i, { variable: e.target.value.replace(/[{}\s]/g, '') })}
              />
            </div>
          </div>
          <button className="btn-ghost text-muted hover:text-danger" onClick={() => set(rules.filter((_, j) => j !== i))} aria-label="Remove rule">
            <Trash2 size={16} />
          </button>
        </div>
      ))}
      <button className="btn-outline self-start" onClick={() => set([...rules, { source: 'body', path: '', variable: '', enabled: true }])}>
        <Plus size={16} /> Add rule
      </button>
    </div>
  )
}

function SettingsTab() {
  const [spec, update] = useSpec()
  const proxies = useApp((s) => s.proxies)
  const proxiesLoaded = useApp((s) => s.proxiesLoaded)
  const defaultProxyId = useApp((s) => s.defaultProxyId)
  const o = spec.options
  const proxyInfo = describeRequestProxy(o.proxy, proxies, defaultProxyId, proxiesLoaded)
  const set = (p: Partial<RequestSpec['options']>) => update((s) => ({ ...s, options: { ...s.options, ...p } }))
  return (
    <div className="flex max-w-md flex-col gap-3">
      <div>
        <label className="label" htmlFor="req-timeout">
          Timeout (ms)
        </label>
        <input
          id="req-timeout"
          className="field mono"
          type="number"
          inputMode="numeric"
          min={100}
          step={1000}
          value={o.timeoutMs}
          onChange={(e) => set({ timeoutMs: Math.max(0, parseInt(e.target.value || '0', 10)) })}
        />
      </div>
      <div>
        <label className="label" htmlFor="req-proxy">
          Proxy
        </label>
        <select
          id="req-proxy"
          className="field"
          value={o.proxy}
          onChange={(e) => set({ proxy: e.target.value })}
        >
          <option value="">{inheritProxyLabel(proxies, defaultProxyId)}</option>
          <option value="direct">Direct</option>
          {proxies.map((p) => (
            <option key={p.id} value={String(p.id)}>
              {p.name}
            </option>
          ))}
          {(proxyInfo.kind === 'missing' || proxyInfo.kind === 'loading') && (
            <option value={o.proxy}>{proxyInfo.label}</option>
          )}
        </select>
        {proxyInfo.kind === 'missing' && (
          <p className="mt-1 text-xs text-danger">
            Saved proxy #{o.proxy} no longer exists. Choose another proxy, Direct, or Inherit.
          </p>
        )}
      </div>
      <Toggle checked={o.followRedirects} onChange={(followRedirects) => set({ followRedirects })} label="Follow redirects (max 10)" />
      <Toggle checked={o.verifySSL} onChange={(verifySSL) => set({ verifySSL })} label="Verify SSL certificates" />
      {!o.verifySSL && <p className="text-xs text-warn">TLS certificate errors will be ignored for this request.</p>}
    </div>
  )
}
