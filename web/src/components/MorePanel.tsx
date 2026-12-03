import { useEffect, useState, type ReactNode } from 'react'
import { DatabaseBackup, Download, Info, Lock, Monitor, Moon, Smartphone, Sun, Upload } from 'lucide-react'
import { api } from '../api'
import { loadThemePref, setThemePref, type ThemePref } from '../lib/theme'
import { useApp } from '../store'
import { ProxiesSection } from './ProxiesPanel'
import { cx, Toggle } from './ui'

const THEME_OPTIONS: { id: ThemePref; label: string; icon: ReactNode }[] = [
  { id: 'dark', label: 'Dark', icon: <Moon size={16} /> },
  { id: 'light', label: 'Light', icon: <Sun size={16} /> },
  { id: 'system', label: 'System', icon: <Monitor size={16} /> },
]

/** Dark / Light / System segmented control. The choice is stored per device. */
function ThemeToggle() {
  const [pref, setPref] = useState<ThemePref>(loadThemePref)
  return (
    <div role="radiogroup" aria-label="Theme" className="grid grid-cols-3 gap-1 rounded-lg border border-line bg-panel-2 p-1">
      {THEME_OPTIONS.map((o) => (
        <button
          key={o.id}
          role="radio"
          aria-checked={pref === o.id}
          onClick={() => {
            setThemePref(o.id)
            setPref(o.id)
          }}
          className={cx(
            'flex min-h-10 items-center justify-center gap-1.5 rounded-md text-sm transition-colors',
            pref === o.id ? 'bg-panel font-medium text-fg shadow-sm' : 'text-muted hover:text-fg',
          )}
        >
          {o.icon}
          {o.label}
        </button>
      ))}
    </div>
  )
}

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
  const [secrets, setSecrets] = useState(false)
  const [version, setVersion] = useState('')
  const [canInstall, setCanInstall] = useState(!!deferredInstall)

  useEffect(() => {
    api.health().then((h) => setVersion(h.version)).catch(() => {})
    const on = () => setCanInstall(true)
    window.addEventListener('beforeinstallprompt', on)
    return () => window.removeEventListener('beforeinstallprompt', on)
  }, [])

  const standalone = window.matchMedia('(display-mode: standalone)').matches

  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-3">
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

      <ProxiesSection />

      <section className="mb-6">
        <h3 className="label mb-2">App</h3>
        <div className="flex flex-col gap-2">
          <ThemeToggle />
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
