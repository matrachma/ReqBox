import { useEffect, useState } from 'react'
import { DatabaseBackup, Download, Globe, Info, Lock, Monitor, Moon, Smartphone, Sun, Upload } from 'lucide-react'
import { api } from '../api'
import { useTheme } from '../lib/theme'
import { useApp } from '../store'
import ProxiesPanel from './ProxiesPanel'
import { cx, Toggle } from './ui'

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: string }>
}

let deferredInstall: BeforeInstallPromptEvent | null = null
window.addEventListener('beforeinstallprompt', (e) => {
  e.preventDefault()
  deferredInstall = e as BeforeInstallPromptEvent
})

export default function MorePanel() {
  const setDialog = useApp((s) => s.setDialog)
  const pinEnabled = useApp((s) => s.pinEnabled)
  const proxies = useApp((s) => s.proxies)
  const { preference, setPreference } = useTheme()
  const [secrets, setSecrets] = useState(false)
  const [version, setVersion] = useState('')
  const [canInstall, setCanInstall] = useState(!!deferredInstall)
  const [showProxies, setShowProxies] = useState(false)

  useEffect(() => {
    api.health().then((h) => setVersion(h.version)).catch(() => {})
    const on = () => setCanInstall(true)
    window.addEventListener('beforeinstallprompt', on)
    return () => window.removeEventListener('beforeinstallprompt', on)
  }, [])

  if (showProxies) {
    return <ProxiesPanel onBack={() => setShowProxies(false)} />
  }

  const standalone = window.matchMedia('(display-mode: standalone)').matches

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-3">
      <section className="mb-6">
        <h3 className="label mb-2">Network</h3>
        <div className="flex flex-col gap-2">
          <button className="btn-outline justify-start" onClick={() => setShowProxies(true)}>
            <Globe size={18} />
            <span className="flex-1 text-left">Saved proxies</span>
            <span className="text-xs text-muted">{proxies.length}</span>
          </button>
        </div>
      </section>

      <section className="mb-6">
        <h3 className="label mb-2">Data</h3>
        <div className="flex flex-col gap-2">
          <button className="btn-outline justify-start" onClick={() => setDialog('import', true)}>
            <Upload size={18} /> Import (cURL, Postman, .http, backup)
          </button>
          <a className="btn-outline justify-start" href={`/api/export/backup${secrets ? '?secrets=1' : ''}`}>
            <DatabaseBackup size={18} /> Export full backup (JSON)
          </a>
          <Toggle checked={secrets} onChange={setSecrets} label="Include secret variable values in backup" />
        </div>
      </section>

      <section className="mb-6">
        <h3 className="label mb-2">App</h3>
        <div className="flex flex-col gap-3">
          <div>
            <span className="mb-1.5 block text-xs text-muted">Theme</span>
            <div className="grid grid-cols-3 gap-1 rounded-lg border border-line bg-panel-2 p-1" role="radiogroup" aria-label="Theme">
              {(
                [
                  { id: 'dark', label: 'Dark', icon: <Moon size={14} /> },
                  { id: 'light', label: 'Light', icon: <Sun size={14} /> },
                  { id: 'system', label: 'System', icon: <Monitor size={14} /> },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  role="radio"
                  aria-checked={preference === opt.id}
                  onClick={() => setPreference(opt.id)}
                  className={cx(
                    'flex min-h-9 items-center justify-center gap-1.5 rounded-md px-2 text-xs font-medium transition-colors',
                    preference === opt.id ? 'bg-accent text-on-accent' : 'text-muted hover:text-fg',
                  )}
                >
                  {opt.icon}
                  {opt.label}
                </button>
              ))}
            </div>
          </div>
          {!standalone && canInstall && (
            <button
              className="btn-outline justify-start"
              onClick={async () => {
                await deferredInstall?.prompt()
                deferredInstall = null
                setCanInstall(false)
              }}
            >
              <Smartphone size={18} /> Install ReqBox as an app
            </button>
          )}
          {!standalone && !canInstall && (
            <p className="flex gap-2 text-xs text-muted">
              <Download size={14} className="shrink-0" /> To install, open ReqBox via http://localhost in Chrome and use “Add to Home screen”.
            </p>
          )}
          {pinEnabled && (
            <button
              className="btn-outline justify-start"
              onClick={async () => {
                await api.logout()
                useApp.setState({ locked: true })
              }}
            >
              <Lock size={18} /> Lock
            </button>
          )}
        </div>
      </section>

      <section>
        <h3 className="label mb-2">About</h3>
        <p className="flex items-start gap-2 text-sm text-muted">
          <Info size={16} className="mt-0.5 shrink-0" />
          <span>
            ReqBox {version && <span className="mono">v{version}</span>} — a self-hosted, mobile-first API client. Requests run on the
            ReqBox server, so there are no browser CORS limits.
          </span>
        </p>
      </section>
    </div>
  )
}
