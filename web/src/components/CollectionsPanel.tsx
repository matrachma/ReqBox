import { useState } from 'react'
import {
  ChevronRight,
  Copy,
  Download,
  FilePlus2,
  Folder,
  FolderOpen,
  FolderPlus,
  Library,
  MoreVertical,
  MoveRight,
  Pencil,
  Plus,
  Trash2,
  Upload,
} from 'lucide-react'
import { api } from '../api'
import { newSpec } from '../lib/spec'
import { confirmAction, promptText, showActions, useApp } from '../store'
import type { CollectionNode, FolderNode, RequestSummary } from '../types'
import { cx, Empty, MethodBadge } from './ui'

export interface Destination {
  label: string
  collectionId: number
  folderId: number | null
  depth: number
}

/** Flatten collections/folders into a pick list for save / move dialogs. */
export function destinations(tree: CollectionNode[]): Destination[] {
  const out: Destination[] = []
  const walk = (c: CollectionNode, fs: FolderNode[], depth: number, prefix: string) => {
    for (const f of fs) {
      out.push({ label: `${prefix} / ${f.name}`, collectionId: c.id, folderId: f.id, depth })
      walk(c, f.folders, depth + 1, `${prefix} / ${f.name}`)
    }
  }
  for (const c of tree) {
    out.push({ label: c.name, collectionId: c.id, folderId: null, depth: 0 })
    walk(c, c.folders, 1, c.name)
  }
  return out
}

function errText(e: unknown) {
  return e instanceof Error ? e.message : String(e)
}

export default function CollectionsPanel() {
  const tree = useApp((s) => s.tree)
  const refreshTree = useApp((s) => s.refreshTree)
  const toast = useApp((s) => s.toast)
  const setDialog = useApp((s) => s.setDialog)
  const [filter, setFilter] = useState('')

  const createCollection = async () => {
    const name = await promptText('New collection', '', 'My API')
    if (!name) return
    try {
      await api.createCollection(name)
      await refreshTree()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const q = filter.trim().toLowerCase()
  const visible = q ? tree.map((c) => filterCollection(c, q)).filter((c): c is CollectionNode => c !== null) : tree

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 border-b border-line p-2">
        <input className="field-sm flex-1" placeholder="Search requests" value={filter} onChange={(e) => setFilter(e.target.value)} />
        <button className="btn-ghost" onClick={() => setDialog('import', true)} title="Import" aria-label="Import">
          <Upload size={18} />
        </button>
        <button className="btn-ghost" onClick={createCollection} title="New collection" aria-label="New collection">
          <Plus size={20} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto py-1">
        {tree.length === 0 ? (
          <Empty
            icon={<Library size={36} />}
            title="No collections yet"
            hint="Group saved requests into collections and folders, or import from Postman, cURL or .http files."
            action={
              <div className="mt-2 flex gap-2">
                <button className="btn-primary" onClick={createCollection}>
                  <Plus size={16} /> New collection
                </button>
                <button className="btn-outline" onClick={() => setDialog('import', true)}>
                  <Upload size={16} /> Import
                </button>
              </div>
            }
          />
        ) : (
          visible.map((c) => <CollectionItem key={c.id} c={c} forceOpen={!!q} />)
        )}
      </div>
    </div>
  )
}

function filterCollection(c: CollectionNode, q: string): CollectionNode | null {
  const match = (r: RequestSummary) => r.name.toLowerCase().includes(q) || r.url.toLowerCase().includes(q)
  const ff = (fs: FolderNode[]): FolderNode[] =>
    fs
      .map((f) => ({ ...f, folders: ff(f.folders), requests: f.requests.filter(match) }))
      .filter((f) => f.requests.length || f.folders.length || f.name.toLowerCase().includes(q))
  const folders = ff(c.folders)
  const requests = c.requests.filter(match)
  if (!folders.length && !requests.length && !c.name.toLowerCase().includes(q)) return null
  return { ...c, folders, requests }
}

function useTreeActions() {
  const refreshTree = useApp((s) => s.refreshTree)
  const toast = useApp((s) => s.toast)
  const openRequest = useApp((s) => s.openRequest)
  const run = async (fn: () => Promise<unknown>) => {
    try {
      await fn()
      await refreshTree()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }
  const addRequest = async (collectionId: number, folderId: number | null) => {
    const name = await promptText('New request', 'New request')
    if (!name) return
    try {
      const r = await api.createRequest({ collectionId, folderId, name, spec: newSpec() })
      await refreshTree()
      await openRequest(r.id)
    } catch (e) {
      toast(errText(e), 'error')
    }
  }
  const addFolder = async (collectionId: number, parentId: number | null) => {
    const name = await promptText('New folder', '', 'Folder name')
    if (name) await run(() => api.createFolder(collectionId, parentId, name))
  }
  return { run, addRequest, addFolder }
}

function CollectionItem({ c, forceOpen }: { c: CollectionNode; forceOpen: boolean }) {
  const [open, setOpen] = useState(true)
  const { run, addRequest, addFolder } = useTreeActions()
  const menu = () =>
    showActions(c.name, [
      { label: 'Add request', icon: <FilePlus2 size={18} />, onSelect: () => addRequest(c.id, null) },
      { label: 'Add folder', icon: <FolderPlus size={18} />, onSelect: () => addFolder(c.id, null) },
      {
        label: 'Rename',
        icon: <Pencil size={18} />,
        onSelect: async () => {
          const name = await promptText('Rename collection', c.name)
          if (name) await run(() => api.updateCollection(c.id, name, c.description))
        },
      },
      {
        label: 'Export (ReqBox JSON)',
        icon: <Download size={18} />,
        onSelect: () => {
          window.location.href = `/api/collections/${c.id}/export`
        },
      },
      {
        label: 'Delete',
        icon: <Trash2 size={18} />,
        danger: true,
        onSelect: async () => {
          if (await confirmAction(`Delete “${c.name}”?`, 'All folders and requests inside will be deleted.'))
            await run(() => api.deleteCollection(c.id))
        },
      },
    ])
  const isOpen = open || forceOpen
  const count = c.requests.length + c.folders.length
  return (
    <div className="mb-1">
      <div className="flex items-center pr-1">
        <button className="flex min-h-11 min-w-0 flex-1 items-center gap-2 px-2 text-left" onClick={() => setOpen(!open)}>
          <ChevronRight size={16} className={cx('shrink-0 text-muted transition-transform', isOpen && 'rotate-90')} />
          <Library size={16} className="shrink-0 text-accent" />
          <span className="truncate text-sm font-semibold">{c.name}</span>
        </button>
        <button className="btn-ghost text-muted" onClick={menu} aria-label={`${c.name} actions`}>
          <MoreVertical size={18} />
        </button>
      </div>
      {isOpen && (
        <div>
          {c.folders.map((f) => (
            <FolderItem key={f.id} f={f} depth={1} forceOpen={forceOpen} />
          ))}
          {c.requests.map((r) => (
            <RequestItem key={r.id} r={r} depth={1} />
          ))}
          {count === 0 && (
            <button className="btn-ghost ml-8 text-xs text-muted" onClick={() => addRequest(c.id, null)}>
              <Plus size={14} /> Add a request
            </button>
          )}
        </div>
      )}
    </div>
  )
}

function FolderItem({ f, depth, forceOpen }: { f: FolderNode; depth: number; forceOpen: boolean }) {
  const [open, setOpen] = useState(false)
  const tree = useApp((s) => s.tree)
  const { run, addRequest, addFolder } = useTreeActions()
  const menu = () =>
    showActions(f.name, [
      { label: 'Add request', icon: <FilePlus2 size={18} />, onSelect: () => addRequest(f.collectionId, f.id) },
      { label: 'Add folder', icon: <FolderPlus size={18} />, onSelect: () => addFolder(f.collectionId, f.id) },
      {
        label: 'Rename',
        icon: <Pencil size={18} />,
        onSelect: async () => {
          const name = await promptText('Rename folder', f.name)
          if (name) await run(() => api.updateFolder(f.id, name, f.parentId))
        },
      },
      {
        label: 'Move',
        icon: <MoveRight size={18} />,
        onSelect: () => {
          const dests = destinations(tree).filter((d) => d.collectionId === f.collectionId && d.folderId !== f.id)
          showActions(
            `Move “${f.name}” to…`,
            dests.map((d) => ({
              label: d.label,
              onSelect: () => run(() => api.updateFolder(f.id, f.name, d.folderId)),
            })),
          )
        },
      },
      {
        label: 'Delete',
        icon: <Trash2 size={18} />,
        danger: true,
        onSelect: async () => {
          if (await confirmAction(`Delete folder “${f.name}”?`, 'Everything inside will be deleted.')) await run(() => api.deleteFolder(f.id))
        },
      },
    ])
  const isOpen = open || forceOpen
  return (
    <div>
      <div className="flex items-center pr-1" style={{ paddingLeft: depth * 12 }}>
        <button className="flex min-h-11 min-w-0 flex-1 items-center gap-2 px-2 text-left" onClick={() => setOpen(!open)}>
          <ChevronRight size={14} className={cx('shrink-0 text-muted transition-transform', isOpen && 'rotate-90')} />
          {isOpen ? <FolderOpen size={16} className="shrink-0 text-muted" /> : <Folder size={16} className="shrink-0 text-muted" />}
          <span className="truncate text-sm">{f.name}</span>
        </button>
        <button className="btn-ghost text-muted" onClick={menu} aria-label={`${f.name} actions`}>
          <MoreVertical size={16} />
        </button>
      </div>
      {isOpen && (
        <>
          {f.folders.map((sub) => (
            <FolderItem key={sub.id} f={sub} depth={depth + 1} forceOpen={forceOpen} />
          ))}
          {f.requests.map((r) => (
            <RequestItem key={r.id} r={r} depth={depth + 1} />
          ))}
        </>
      )}
    </div>
  )
}

function RequestItem({ r, depth }: { r: RequestSummary; depth: number }) {
  const openRequest = useApp((s) => s.openRequest)
  const activeId = useApp((s) => s.draft.id)
  const tree = useApp((s) => s.tree)
  const onDeleted = useApp((s) => s.onRequestDeleted)
  const { run } = useTreeActions()
  const menu = () =>
    showActions(r.name, [
      {
        label: 'Rename',
        icon: <Pencil size={18} />,
        onSelect: async () => {
          const name = await promptText('Rename request', r.name)
          if (!name) return
          await run(async () => {
            const full = await api.getRequest(r.id)
            await api.updateRequest(r.id, { collectionId: full.collectionId, folderId: full.folderId, name, spec: full.spec })
            if (useApp.getState().draft.id === r.id) useApp.getState().setName(name)
          })
        },
      },
      { label: 'Duplicate', icon: <Copy size={18} />, onSelect: () => run(() => api.duplicateRequest(r.id)) },
      {
        label: 'Move',
        icon: <MoveRight size={18} />,
        onSelect: () =>
          showActions(
            `Move “${r.name}” to…`,
            destinations(tree).map((d) => ({
              label: d.label,
              onSelect: () =>
                run(async () => {
                  const full = await api.getRequest(r.id)
                  await api.updateRequest(r.id, { collectionId: d.collectionId, folderId: d.folderId, name: full.name, spec: full.spec })
                  const st = useApp.getState()
                  if (st.draft.id === r.id) useApp.setState({ draft: { ...st.draft, collectionId: d.collectionId, folderId: d.folderId } })
                }),
            })),
          ),
      },
      {
        label: 'Delete',
        icon: <Trash2 size={18} />,
        danger: true,
        onSelect: async () => {
          if (await confirmAction(`Delete “${r.name}”?`)) {
            await run(() => api.deleteRequest(r.id))
            onDeleted(r.id)
          }
        },
      },
    ])
  return (
    <div className={cx('flex items-center pr-1', activeId === r.id && 'bg-accent/10')} style={{ paddingLeft: depth * 12 + 12 }}>
      <button className="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 px-2 text-left" onClick={() => openRequest(r.id)}>
        <span className="w-9 shrink-0 text-right">
          <MethodBadge method={r.method} />
        </span>
        <span className="truncate text-sm">{r.name}</span>
      </button>
      <button className="btn-ghost text-muted" onClick={menu} aria-label={`${r.name} actions`}>
        <MoreVertical size={16} />
      </button>
    </div>
  )
}
