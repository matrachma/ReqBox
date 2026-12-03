import { useEffect, useState } from 'react'
import { ArrowLeft, Eye, EyeOff, Globe, Loader2, Plus, Trash2 } from 'lucide-react'
import { api } from '../api'
import { confirmAction, useApp } from '../store'
import type { Proxy, ProxyInput } from '../types'
import { Empty, cx } from './ui'

export function ProxySelector({ className }: { className?: string }) {
  const proxies = useApp((s) => s.proxies)
  const defaultProxyId = useApp((s) => s.defaultProxyId)
  const setDefaultProxy = useApp((s) => s.setDefaultProxy)
  const active = defaultProxyId != null && proxies.some((p) => p.id === defaultProxyId)
  return (
    <select
      aria-label="Default proxy"
      title={active ? 'Default proxy (used by Inherit)' : 'No default proxy'}
      className={cx(
        'min-h-10 min-w-0 max-w-[24vw] sm:max-w-[160px] truncate rounded-lg border px-2 py-2 text-sm outline-none',
        active ? 'border-accent/50 bg-accent/10 text-accent font-medium' : 'border-line bg-panel-2',
        className,
      )}
      value={active ? String(defaultProxyId) : ''}
      onChange={(e) => setDefaultProxy(e.target.value ? Number(e.target.value) : null)}
    >
      <option value="" className="text-fg">
        No proxy
      </option>
      {proxies.map((p) => (
        <option key={p.id} value={p.id} className="text-fg">
          {p.name}
        </option>
      ))}
    </select>
  )
}

export default function ProxiesPanel({ onBack }: { onBack: () => void }) {
  const proxies = useApp((s) => s.proxies)
  const defaultProxyId = useApp((s) => s.defaultProxyId)
  const refreshProxies = useApp((s) => s.refreshProxies)
  const toast = useApp((s) => s.toast)
  const [editing, setEditing] = useState<'new' | number | null>(null)

  useEffect(() => {
    void refreshProxies()
  }, [refreshProxies])

  const remove = async (p: Proxy) => {
    if (!(await confirmAction(`Delete proxy “${p.name}”?`))) return false
    try {
      await api.deleteProxy(p.id)
      await refreshProxies()
      toast('Proxy deleted', 'success')
      return true
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), 'error')
      return false
    }
  }

  if (editing === 'new') {
    return <ProxyForm proxy={null} onDone={() => setEditing(null)} />
  }
  if (editing !== null) {
    const target = proxies.find((p) => p.id === editing)
    if (target) {
      return <ProxyForm key={target.id} proxy={target} onDone={() => setEditing(null)} onDelete={remove} />
    }
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 border-b border-line p-1">
        <button className="btn-ghost" onClick={onBack} aria-label="Back to More">
          <ArrowLeft size={18} />
        </button>
        <h2 className="min-w-0 flex-1 truncate px-1 font-medium">Saved proxies</h2>
        <button className="btn-ghost" onClick={() => setEditing('new')} aria-label="New proxy" title="New proxy">
          <Plus size={20} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {proxies.length === 0 ? (
          <Empty
            icon={<Globe size={36} />}
            title="No saved proxies"
            hint="Save HTTP, HTTPS, or SOCKS5 proxies such as Burp, mitmproxy, or SSH tunnels."
            action={
              <button className="btn-primary mt-2" onClick={() => setEditing('new')}>
                <Plus size={16} /> New proxy
              </button>
            }
          />
        ) : (
          proxies.map((p) => (
            <div key={p.id} className="flex items-center border-b border-line/40 pr-1 pl-3">
              <button
                className="flex min-h-14 min-w-0 flex-1 flex-col justify-center py-2 text-left"
                onClick={() => setEditing(p.id)}
              >
                <span className="flex items-center gap-1.5">
                  <span className="truncate text-sm font-medium">{p.name}</span>
                  {defaultProxyId === p.id && (
                    <span className="shrink-0 rounded-full border border-accent/40 bg-accent/10 px-1.5 py-0.5 text-[10px] font-medium text-accent">
                      Default
                    </span>
                  )}
                </span>
                <span className="mono truncate text-xs text-muted">{p.url}</span>
                {(p.username || p.hasPassword) && (
                  <span className="truncate text-[11px] text-muted/80">
                    {p.username ? `User: ${p.username}` : 'Auth'}
                    {p.hasPassword ? (p.username ? ' · password saved' : 'Password saved') : ''}
                  </span>
                )}
              </button>
              <button
                className="btn-ghost shrink-0 text-muted hover:text-danger"
                onClick={() => void remove(p)}
                aria-label={`Delete ${p.name}`}
              >
                <Trash2 size={16} />
              </button>
            </div>
          ))
        )}
      </div>
    </div>
  )
}

function ProxyForm({
  proxy,
  onDone,
  onDelete,
}: {
  proxy: Proxy | null
  onDone: () => void
  onDelete?: (p: Proxy) => Promise<boolean>
}) {
  const refreshProxies = useApp((s) => s.refreshProxies)
  const toast = useApp((s) => s.toast)

  const [name, setName] = useState(proxy?.name ?? '')
  const [url, setUrl] = useState(proxy?.url ?? '')
  const [username, setUsername] = useState(proxy?.username ?? '')
  const [password, setPassword] = useState('')
  const [clearPassword, setClearPassword] = useState(false)
  const [reveal, setReveal] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const hasStoredPassword = !!proxy?.hasPassword

  const submit = async () => {
    setBusy(true)
    setError('')
    const payload: ProxyInput = {
      name,
      url,
      username,
    }
    if (proxy) {
      if (clearPassword) {
        payload.password = ''
      } else if (password !== '') {
        payload.password = password
      }
    } else if (password !== '') {
      payload.password = password
    }

    try {
      if (proxy) {
        await api.updateProxy(proxy.id, payload)
      } else {
        await api.createProxy(payload)
      }
      await refreshProxies()
      toast(proxy ? 'Proxy updated' : 'Proxy saved', 'success')
      onDone()
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      setError(msg.replace(/^invalid:\s*/i, ''))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="flex min-h-0 flex-1 flex-col"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <div className="flex items-center gap-1 border-b border-line p-1">
        <button type="button" className="btn-ghost" onClick={onDone} aria-label="Back to proxies">
          <ArrowLeft size={18} />
        </button>
        <h2 className="min-w-0 flex-1 truncate px-1 font-medium">{proxy ? 'Edit proxy' : 'New proxy'}</h2>
        {proxy && onDelete && (
          <button
            type="button"
            className="btn-ghost text-danger"
            onClick={async () => {
              if (await onDelete(proxy)) onDone()
            }}
            aria-label="Delete proxy"
          >
            <Trash2 size={18} />
          </button>
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        <div className="flex flex-col gap-4">
          <div>
            <label className="label" htmlFor="proxy-name">
              Name
            </label>
            <input
              id="proxy-name"
              className="field"
              placeholder="Burp Suite"
              value={name}
              onChange={(e) => setName(e.target.value)}
              autoFocus
            />
          </div>

          <div>
            <label className="label" htmlFor="proxy-url">
              URL
            </label>
            <input
              id="proxy-url"
              className="field mono"
              placeholder="http://127.0.0.1:8080"
              value={url}
              autoCapitalize="off"
              autoCorrect="off"
              spellCheck={false}
              onChange={(e) => setUrl(e.target.value)}
            />
            <p className="mt-1 text-xs text-muted">Schemes: http, https, socks5, socks5h. Include port; no credentials in URL.</p>
          </div>

          <div>
            <label className="label" htmlFor="proxy-username">
              Username
            </label>
            <input
              id="proxy-username"
              className="field"
              placeholder="Optional"
              value={username}
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
              onChange={(e) => setUsername(e.target.value)}
            />
          </div>

          <div>
            <label className="label" htmlFor="proxy-password">
              Password
            </label>
            <div className="flex items-center gap-1.5">
              <input
                id="proxy-password"
                className="field min-w-0 flex-1"
                type={reveal && password !== '' ? 'text' : 'password'}
                placeholder={hasStoredPassword ? (clearPassword ? 'Will be cleared' : 'unchanged') : 'Optional'}
                value={password}
                autoComplete="new-password"
                autoCapitalize="off"
                spellCheck={false}
                onChange={(e) => {
                  setPassword(e.target.value)
                  if (e.target.value !== '') setClearPassword(false)
                }}
              />
              {password !== '' && (
                <button
                  type="button"
                  className="btn-ghost shrink-0 px-2"
                  onClick={() => setReveal((r) => !r)}
                  aria-label={reveal ? 'Hide password' : 'Show password'}
                >
                  {reveal ? <EyeOff size={16} /> : <Eye size={16} />}
                </button>
              )}
              {hasStoredPassword && password === '' && (
                <button
                  type="button"
                  className="btn-outline shrink-0"
                  onClick={() => setClearPassword((c) => !c)}
                >
                  {clearPassword ? 'Undo' : 'Clear'}
                </button>
              )}
            </div>
            {hasStoredPassword && (
              <p className="mt-1 text-xs text-muted">
                {clearPassword
                  ? 'Saved password will be cleared on save.'
                  : password === ''
                    ? 'Leave blank to keep the saved password, or enter a new one.'
                    : 'New password will replace the saved password.'}
              </p>
            )}
          </div>

          {error && (
            <div role="alert" className="rounded-lg border border-err-border bg-err-bg px-3 py-2 text-xs text-err-title">
              {error}
            </div>
          )}
        </div>
      </div>

      <div className="safe-bottom flex justify-end gap-2 border-t border-line p-2">
        <button type="button" className="btn-ghost" onClick={onDone}>
          Cancel
        </button>
        <button type="submit" className="btn-primary" disabled={busy}>
          {busy && <Loader2 size={16} className="animate-spin" />} Save
        </button>
      </div>
    </form>
  )
}
