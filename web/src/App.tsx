import { useEffect, useState, type ReactNode } from 'react'
import { Box, History, Library, MoreHorizontal, Send, Upload, Variable } from 'lucide-react'
import { useApp, type View } from './store'
import { statusClass } from './lib/format'
import UrlBar from './components/UrlBar'
import RequestEditor from './components/RequestEditor'
import ResponseViewer from './components/ResponseViewer'
import CollectionsPanel from './components/CollectionsPanel'
import HistoryPanel from './components/HistoryPanel'
import EnvironmentsPanel, { EnvSelector } from './components/EnvironmentsPanel'
import { ProxySelector } from './components/ProxiesPanel'
import MorePanel from './components/MorePanel'
import LockScreen from './components/LockScreen'
import { ExportDialog, ImportDialog, SaveDialog } from './components/Dialogs'
import { HeaderDatalists } from './components/KeyValueEditor'
import { cx, Dialogs, Toasts, useMediaQuery } from './components/ui'

type SideView = Exclude<View, 'request'>

const NAV: { id: View; label: string; icon: ReactNode }[] = [
  { id: 'request', label: 'Request', icon: <Send size={20} /> },
  { id: 'collections', label: 'Collections', icon: <Library size={20} /> },
  { id: 'history', label: 'History', icon: <History size={20} /> },
  { id: 'envs', label: 'Envs', icon: <Variable size={20} /> },
  { id: 'more', label: 'More', icon: <MoreHorizontal size={20} /> },
]

function Header() {
  const setDialog = useApp((s) => s.setDialog)
  return (
    <header className="flex h-13 shrink-0 items-center gap-2 border-b border-line bg-panel px-3" style={{ paddingTop: 'env(safe-area-inset-top)' }}>
      <div className="flex shrink-0 items-center gap-2">
        <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-accent text-on-accent">
          <Box size={17} strokeWidth={2.5} />
        </div>
        <span className="font-semibold tracking-tight">ReqBox</span>
      </div>
      <div className="ml-auto flex min-w-0 items-center justify-end gap-1.5">
        <EnvSelector className="min-w-0" />
        <ProxySelector className="min-w-0" />
      </div>
      <button className="btn-ghost shrink-0" onClick={() => setDialog('import', true)} aria-label="Import" title="Import">
        <Upload size={18} />
      </button>
    </header>
  )
}

function SidePanel({ view }: { view: SideView }) {
  switch (view) {
    case 'collections':
      return <CollectionsPanel />
    case 'history':
      return <HistoryPanel />
    case 'envs':
      return <EnvironmentsPanel />
    case 'more':
      return <MorePanel />
  }
}

function MobilePaneSwitch() {
  const pane = useApp((s) => s.mobilePane)
  const setPane = useApp((s) => s.setMobilePane)
  const result = useApp((s) => s.result)
  const sending = useApp((s) => s.sending)
  const status = result?.response?.status
  return (
    <div className="grid grid-cols-2 gap-1 border-b border-line bg-panel p-1.5">
      {(['request', 'response'] as const).map((p) => (
        <button
          key={p}
          onClick={() => setPane(p)}
          className={cx('chip justify-center gap-2 capitalize', pane === p ? 'bg-tint/10 text-fg' : 'text-muted')}
        >
          {p}
          {p === 'response' && sending && <span className="h-2 w-2 animate-pulse rounded-full bg-accent" />}
          {p === 'response' && !sending && status !== undefined && (
            <span className={cx('mono text-xs font-bold', statusClass(status))}>{status}</span>
          )}
          {p === 'response' && !sending && result?.error && !result.response && <span className="text-xs font-bold text-danger">ERR</span>}
        </button>
      ))}
    </div>
  )
}

function MobileLayout() {
  const view = useApp((s) => s.view)
  const setView = useApp((s) => s.setView)
  const pane = useApp((s) => s.mobilePane)
  const split = useMediaQuery('(min-width: 768px)')
  return (
    <div className="flex h-dvh flex-col">
      <Header />
      <main className="flex min-h-0 flex-1 flex-col bg-bg">
        {view === 'request' ? (
          split ? (
            <div className="grid min-h-0 flex-1 grid-cols-2 divide-x divide-line">
              <div className="flex min-h-0 flex-col">
                <RequestEditor />
              </div>
              <div className="flex min-h-0 flex-col">
                <ResponseViewer />
              </div>
            </div>
          ) : (
            <>
              <MobilePaneSwitch />
              <div className="flex min-h-0 flex-1 flex-col">{pane === 'request' ? <RequestEditor /> : <ResponseViewer />}</div>
            </>
          )
        ) : (
          <SidePanel view={view} />
        )}
      </main>
      {view === 'request' && (
        <div className="shrink-0 border-t border-line bg-panel">
          <UrlBar compact />
        </div>
      )}
      <nav className="safe-bottom grid shrink-0 grid-cols-5 border-t border-line bg-panel" aria-label="Main">
        {NAV.map((n) => (
          <button
            key={n.id}
            onClick={() => setView(n.id)}
            aria-current={view === n.id ? 'page' : undefined}
            className={cx('flex min-h-14 flex-col items-center justify-center gap-0.5 text-[11px]', view === n.id ? 'text-accent' : 'text-muted')}
          >
            {n.icon}
            {n.label}
          </button>
        ))}
      </nav>
    </div>
  )
}

function DesktopLayout() {
  const [side, setSide] = useState<SideView>('collections')
  const tabs = NAV.filter((n) => n.id !== 'request') as { id: SideView; label: string; icon: ReactNode }[]
  return (
    <div className="flex h-dvh flex-col">
      <Header />
      <div className="grid min-h-0 flex-1 grid-cols-[300px_minmax(0,1fr)_minmax(0,1fr)] xl:grid-cols-[340px_minmax(0,1fr)_minmax(0,1fr)]">
        <aside className="flex min-h-0 flex-col border-r border-line bg-panel">
          <div className="grid grid-cols-4 border-b border-line">
            {tabs.map((t) => (
              <button
                key={t.id}
                onClick={() => setSide(t.id)}
                title={t.label}
                className={cx(
                  'flex min-h-11 items-center justify-center gap-1.5 border-b-2 text-xs',
                  side === t.id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                )}
              >
                {t.icon}
              </button>
            ))}
          </div>
          <SidePanel view={side} />
        </aside>
        <section className="flex min-h-0 flex-col border-r border-line">
          <div className="border-b border-line bg-panel">
            <UrlBar />
          </div>
          <RequestEditor />
        </section>
        <section className="flex min-h-0 flex-col">
          <ResponseViewer />
        </section>
      </div>
    </div>
  )
}

export default function App() {
  const locked = useApp((s) => s.locked)
  const init = useApp((s) => s.init)
  const desktop = useMediaQuery('(min-width: 1024px)')

  useEffect(() => {
    void init()
  }, [init])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey
      if (mod && e.key === 'Enter') {
        e.preventDefault()
        void useApp.getState().send()
      } else if (mod && e.key.toLowerCase() === 's') {
        e.preventDefault()
        void useApp.getState().save()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  if (locked)
    return (
      <>
        <LockScreen />
        <Toasts />
      </>
    )

  return (
    <>
      {desktop ? <DesktopLayout /> : <MobileLayout />}
      <HeaderDatalists />
      <SaveDialog />
      <ExportDialog />
      <ImportDialog />
      <Dialogs />
      <Toasts />
    </>
  )
}
