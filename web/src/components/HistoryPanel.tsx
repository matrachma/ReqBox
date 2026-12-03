import { useMemo, useState } from 'react'
import { BookmarkPlus, History, MoreVertical, RotateCcw, Trash2 } from 'lucide-react'
import { api } from '../api'
import { formatMs, statusClass, timeAgo } from '../lib/format'
import { confirmAction, showActions, useApp } from '../store'
import type { HistorySummary } from '../types'
import { viaLabel } from '../lib/proxy'
import { cx, Empty, MethodBadge } from './ui'

function dayLabel(iso: string) {
  const d = new Date(iso)
  const today = new Date()
  const yest = new Date(Date.now() - 86400000)
  if (d.toDateString() === today.toDateString()) return 'Today'
  if (d.toDateString() === yest.toDateString()) return 'Yesterday'
  return d.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' })
}

export default function HistoryPanel() {
  const history = useApp((s) => s.history)
  const refreshHistory = useApp((s) => s.refreshHistory)
  const openHistory = useApp((s) => s.openHistory)
  const setDialog = useApp((s) => s.setDialog)
  const toast = useApp((s) => s.toast)
  const [filter, setFilter] = useState('')

  const groups = useMemo(() => {
    const q = filter.trim().toLowerCase()
    const list = q ? history.filter((h) => h.url.toLowerCase().includes(q) || h.method.toLowerCase() === q) : history
    const out: { day: string; items: HistorySummary[] }[] = []
    for (const h of list) {
      const day = dayLabel(h.createdAt)
      if (!out.length || out[out.length - 1].day !== day) out.push({ day, items: [] })
      out[out.length - 1].items.push(h)
    }
    return out
  }, [history, filter])

  const clearAll = async () => {
    if (!(await confirmAction('Clear all history?'))) return
    await api.clearHistory()
    await refreshHistory()
  }

  const menu = (h: HistorySummary) =>
    showActions(`${h.method} ${h.url}`, [
      { label: 'Open', icon: <RotateCcw size={18} />, onSelect: () => openHistory(h.id) },
      {
        label: 'Save to collection',
        icon: <BookmarkPlus size={18} />,
        onSelect: async () => {
          await openHistory(h.id)
          setDialog('save', true)
        },
      },
      {
        label: 'Delete',
        icon: <Trash2 size={18} />,
        danger: true,
        onSelect: async () => {
          try {
            await api.deleteHistory(h.id)
            await refreshHistory()
          } catch (e) {
            toast(String(e), 'error')
          }
        },
      },
    ])

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 border-b border-line p-2">
        <input className="field-sm flex-1" placeholder="Filter by URL or method" value={filter} onChange={(e) => setFilter(e.target.value)} />
        {history.length > 0 && (
          <button className="btn-ghost text-muted" onClick={clearAll} title="Clear history" aria-label="Clear history">
            <Trash2 size={18} />
          </button>
        )}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {history.length === 0 && (
          <Empty icon={<History size={36} />} title="No history yet" hint="Every request you send is logged here (last 200)." />
        )}
        {groups.map((g) => (
          <div key={g.day}>
            <div className="sticky top-0 z-10 bg-panel/95 px-3 py-1.5 text-xs font-semibold tracking-wide text-muted uppercase backdrop-blur">
              {g.day}
            </div>
            {g.items.map((h) => (
              <div key={h.id} className="flex items-center border-b border-line/40 pr-1">
                <button className="flex min-h-14 min-w-0 flex-1 items-center gap-2.5 px-3 text-left" onClick={() => openHistory(h.id)}>
                  <span className="w-9 shrink-0 text-right">
                    <MethodBadge method={h.method} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="mono block truncate text-[13px]">{h.url.replace(/^https?:\/\//, '')}</span>
                    <span className="flex gap-3 text-xs text-muted">
                      <span className={cx('mono font-semibold', h.error ? 'text-danger' : statusClass(h.status))}>
                        {h.error ? 'ERR' : h.status}
                      </span>
                      <span className="mono">{formatMs(h.durationMs)}</span>
                      <span>{timeAgo(h.createdAt)}</span>
                      {h.proxy && h.proxy !== 'direct' && <span className="truncate text-accent">{viaLabel(h.proxy)}</span>}
                    </span>
                  </span>
                </button>
                <button className="btn-ghost text-muted" onClick={() => menu(h)} aria-label="History actions">
                  <MoreVertical size={16} />
                </button>
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  )
}
