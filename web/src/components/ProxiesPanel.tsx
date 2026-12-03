import { useEffect, useState } from 'react'
import { Plus, Route, Star, Trash2 } from 'lucide-react'
import { api } from '../api'
import { confirmAction, useApp } from '../store'
import type { Proxy, ProxyInput } from '../types'
import { cx, Sheet } from './ui'

/** Global default proxy chip shown next to the environment selector. */
export function ProxySelector({ className }: { className?: string }) {
  const proxies = useApp((s) => s.proxies)
  const defaultProxyId = useApp((s) => s.defaultProxyId)
  const setDefaultProxy = useApp((s) => s.setDefaultProxy)
  if (proxies.length === 0) return null
  const active = defaultProxyId != null && proxies.some((p) => p.id === defaultProxyId)
  return (
    <label
      className={cx(
        'relative flex min-h-10 max-w-[30vw] shrink-0 items-center gap-1 rounded-lg border px-2 text-sm sm:max-w-48',
        active ? 'border-accent/60 bg-accent/10 text-accent' : 'border-line bg-panel-2 text-muted',
        className,
      )}
      title="Default proxy for requests that inherit"
    >
      <Route size={15} className="shrink-0" />
      <select
        aria-label="Default proxy"
        className="min-w-0 flex-1 truncate bg-transparent pr-1 outline-none"
        value={active ? defaultProxyId : ''}
        onChange={(e) => setDefaultProxy(e.target.value ? Number(e.target.value) : null)}
      >
        <option value="">No proxy</option>
        {proxies.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
    </label>
  )
}

/** Proxy list + editor, shown in the More panel. */
export function ProxiesSection() {
  const proxies = useApp((s) => s.proxies)
  const defaultProxyId = useApp((s) => s.defaultProxyId)
  const setDefaultProxy = useApp((s) => s.setDefaultProxy)
  const [editing, setEditing] = useState<Proxy | 'new' | null>(null)

  return (
    <section className="mb-6">
      <div className="mb-2 flex items-center">
        <h3 className="label mb-0 flex-1">Proxies</h3>
        <button className="btn-ghost min-h-9 text-sm" onClick={() => setEditing('new')}>
          <Plus size={16} /> Add
        </button>
      </div>
      {proxies.length === 0 ? (
        <p className="text-xs text-muted">
          Save HTTP, HTTPS or SOCKS5 proxies (Burp, mitmproxy, an SSH tunnel…), pick a default, or pin a request to one in its Settings tab.
        </p>
      ) : (
        <div className="overflow-hidden rounded-lg border border-line">
          {proxies.map((p) => {
            const isDefault = p.id === defaultProxyId
            return (
              <div key={p.id} className="flex items-center border-b border-line/60 last:border-b-0">
                <button
                  className="flex h-14 w-11 shrink-0 items-center justify-center"
                  onClick={() => setDefaultProxy(isDefault ? null : p.id)}
                  aria-label={isDefault ? `Unset ${p.name} as default` : `Use ${p.name} as default`}
                  title={isDefault ? 'Default proxy (tap to unset)' : 'Make default'}
                >
                  <Star size={18} className={isDefault ? 'fill-accent text-accent' : 'text-faint'} />
                </button>
                <button className="flex min-h-14 min-w-0 flex-1 flex-col justify-center pr-3 text-left" onClick={() => setEditing(p)}>
                  <span className="truncate text-sm font-medium">
                    {p.name}
                    {isDefault && <span className="ml-2 text-xs font-normal text-accent">default</span>}
                  </span>
                  <span className="truncate text-xs text-muted">
                    <span className="mono">{p.url}</span>
                    {p.username && <span> · {p.username}</span>}
                  </span>
                </button>
              </div>
            )
          })}
        </div>
      )}
      <ProxyEditor proxy={editing} onClose={() => setEditing(null)} />
    </section>
  )
}

function ProxyEditor({ proxy, onClose }: { proxy: Proxy | 'new' | null; onClose: () => void }) {
  const refreshProxies = useApp((s) => s.refreshProxies)
  const toast = useApp((s) => s.toast)
  const isNew = proxy === 'new'
  const existing = proxy && proxy !== 'new' ? proxy : null
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [pwTouched, setPwTouched] = useState(false)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    setName(existing?.name ?? '')
    setUrl(existing?.url ?? '')
    setUsername(existing?.username ?? '')
    setPassword('')
    setPwTouched(false)
    setErr('')
  }, [proxy]) // eslint-disable-line react-hooks/exhaustive-deps

  const save = async () => {
    setBusy(true)
    setErr('')
    const input: ProxyInput = { name, url, username }
    // On edit, an untouched password field keeps the stored one.
    if (isNew || pwTouched) input.password = password
    try {
      if (existing) await api.updateProxy(existing.id, input)
      else await api.createProxy(input)
      await refreshProxies()
      toast(existing ? 'Proxy saved' : 'Proxy added', 'success')
      onClose()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!existing) return
    if (!(await confirmAction(`Delete proxy “${existing.name}”?`, 'Requests pinned to it will fail to send until you pick another proxy.'))) return
    try {
      await api.deleteProxy(existing.id)
      await refreshProxies()
      onClose()
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), 'error')
    }
  }

  const pwPlaceholder = existing?.hasPassword && !pwTouched ? '•••••• (unchanged)' : 'optional'

  return (
    <Sheet
      open={proxy !== null}
      onClose={onClose}
      title={isNew ? 'New proxy' : 'Edit proxy'}
      footer={
        <>
          {existing && (
            <button className="btn-ghost mr-auto text-danger" onClick={remove} aria-label="Delete proxy">
              <Trash2 size={18} /> Delete
            </button>
          )}
          <button className="btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button className="btn-primary" onClick={save} disabled={busy}>
            Save
          </button>
        </>
      }
    >
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <div>
          <label className="label" htmlFor="proxy-name">
            Name
          </label>
          <input id="proxy-name" className="field" value={name} placeholder="Burp" onChange={(e) => setName(e.target.value)} />
        </div>
        <div>
          <label className="label" htmlFor="proxy-url">
            URL
          </label>
          <input
            id="proxy-url"
            className="field mono"
            value={url}
            placeholder="http://127.0.0.1:8080"
            inputMode="url"
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            onChange={(e) => setUrl(e.target.value)}
          />
          <p className="mt-1 text-xs text-muted">
            <span className="mono">http</span>, <span className="mono">https</span>, <span className="mono">socks5</span> (local DNS) or{' '}
            <span className="mono">socks5h</span> (DNS at the proxy). Put credentials below, not in the URL.
          </p>
        </div>
        <div className="grid grid-cols-1 gap-3 min-[400px]:grid-cols-2">
          <div>
            <label className="label" htmlFor="proxy-user">
              Username
            </label>
            <input
              id="proxy-user"
              className="field"
              value={username}
              placeholder="optional"
              autoCapitalize="off"
              autoCorrect="off"
              autoComplete="off"
              onChange={(e) => setUsername(e.target.value)}
            />
          </div>
          <div>
            <label className="label" htmlFor="proxy-pass">
              Password
            </label>
            <input
              id="proxy-pass"
              className="field"
              type="password"
              value={password}
              placeholder={pwPlaceholder}
              autoComplete="new-password"
              onChange={(e) => {
                setPassword(e.target.value)
                setPwTouched(true)
              }}
            />
            {existing?.hasPassword && !pwTouched && (
              <button
                type="button"
                className="mt-1 text-xs text-muted underline"
                onClick={() => {
                  setPassword('')
                  setPwTouched(true)
                }}
              >
                Clear stored password
              </button>
            )}
            {existing?.hasPassword && pwTouched && password === '' && (
              <p className="mt-1 text-xs text-warn">The stored password will be removed.</p>
            )}
          </div>
        </div>
        {err && <p className="text-sm text-danger">{err}</p>}
        <button type="submit" className="hidden" />
      </form>
    </Sheet>
  )
}
