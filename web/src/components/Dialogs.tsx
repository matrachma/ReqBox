import { useEffect, useRef, useState } from 'react'
import { Check, Copy, FileUp, Loader2 } from 'lucide-react'
import { api } from '../api'
import { copyText } from '../lib/format'
import { useApp } from '../store'
import { destinations } from './CollectionsPanel'
import Code from './LazyCode'
import { Sheet, Tabs, Toggle } from './ui'

export function SaveDialog() {
  const open = useApp((s) => s.saveDialogOpen)
  const setDialog = useApp((s) => s.setDialog)
  return (
    <Sheet open={open} onClose={() => setDialog('save', false)} title="Save request">
      {open && <SaveForm onCancel={() => setDialog('save', false)} />}
    </Sheet>
  )
}

// Mounted fresh each time the dialog opens, so defaults are computed
// synchronously (no effect racing with the user's first keystrokes).
function SaveForm({ onCancel }: { onCancel: () => void }) {
  const draft = useApp((s) => s.draft)
  const tree = useApp((s) => s.tree)
  const saveAs = useApp((s) => s.saveAs)
  const toast = useApp((s) => s.toast)
  const refreshTree = useApp((s) => s.refreshTree)
  const dests = destinations(tree)
  const [name, setName] = useState(() =>
    draft.name === 'Untitled request' && draft.spec.url
      ? `${draft.spec.method} ${draft.spec.url.replace(/^https?:\/\//, '')}`.slice(0, 80)
      : draft.name,
  )
  const [dest, setDest] = useState(() => {
    const cur = dests.find((d) => d.collectionId === draft.collectionId && d.folderId === draft.folderId)
    return cur ? `${cur.collectionId}:${cur.folderId ?? ''}` : dests[0] ? `${dests[0].collectionId}:` : 'new'
  })
  const [newCol, setNewCol] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (!name.trim()) return
    setBusy(true)
    try {
      let collectionId: number
      let folderId: number | null = null
      if (dest === 'new') {
        const c = await api.createCollection(newCol.trim() || 'My Collection')
        collectionId = c.id
        await refreshTree()
      } else {
        const [c, f] = dest.split(':')
        collectionId = Number(c)
        folderId = f ? Number(f) : null
      }
      await saveAs(name.trim(), collectionId, folderId)
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <div>
        <label className="label">Name</label>
        <input className="field" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
      </div>
      <div>
        <label className="label">Save to</label>
        <select className="field" value={dest} onChange={(e) => setDest(e.target.value)}>
          {dests.map((d) => (
            <option key={`${d.collectionId}:${d.folderId ?? ''}`} value={`${d.collectionId}:${d.folderId ?? ''}`}>
              {'\u00a0\u00a0'.repeat(d.depth)}
              {d.folderId ? '📁 ' : ''}
              {d.label.split(' / ').pop()}
            </option>
          ))}
          <option value="new">+ New collection…</option>
        </select>
      </div>
      {dest === 'new' && (
        <div>
          <label className="label">Collection name</label>
          <input className="field" value={newCol} placeholder="My Collection" onChange={(e) => setNewCol(e.target.value)} />
        </div>
      )}
      <div className="flex justify-end gap-2">
        <button type="button" className="btn-ghost" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="btn-primary" disabled={busy || !name.trim()}>
          {busy && <Loader2 size={16} className="animate-spin" />} Save
        </button>
      </div>
    </form>
  )
}

const FORMATS = [
  { id: 'curl', label: 'cURL' },
  { id: 'http', label: '.http' },
  { id: 'python', label: 'Python' },
  { id: 'fetch', label: 'JS fetch' },
] as const
type Format = (typeof FORMATS)[number]['id']

export function ExportDialog() {
  const open = useApp((s) => s.exportDialogOpen)
  const setDialog = useApp((s) => s.setDialog)
  const draft = useApp((s) => s.draft)
  const [format, setFormat] = useState<Format>(() => (localStorage.getItem('reqbox-export-format') as Format) || 'curl')
  const [resolve, setResolve] = useState(false)
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!open) return
    localStorage.setItem('reqbox-export-format', format)
    let cancelled = false
    api
      .exportCode({ request: draft.spec, format, name: draft.name, resolve })
      .then((r) => !cancelled && (setCode(r.code), setErr('')))
      .catch((e) => !cancelled && setErr(String(e.message ?? e)))
    return () => {
      cancelled = true
    }
  }, [open, format, resolve, draft])

  return (
    <Sheet open={open} onClose={() => setDialog('export', false)} title="Generate code" wide>
      <div className="flex flex-col gap-3">
        <Tabs tabs={FORMATS.map((f) => ({ id: f.id, label: f.label }))} value={format} onChange={setFormat} />
        <div className="flex items-center justify-between gap-2">
          <Toggle checked={resolve} onChange={setResolve} label="Substitute variables" />
          <button
            className="btn-primary"
            onClick={async () => {
              if (await copyText(code)) {
                setCopied(true)
                setTimeout(() => setCopied(false), 1200)
              }
            }}
          >
            {copied ? <Check size={16} /> : <Copy size={16} />} Copy
          </button>
        </div>
        {err ? (
          <p className="text-sm text-danger">{err}</p>
        ) : (
          <Code value={code} readOnly wrap={false} className="h-[50dvh] overflow-hidden rounded-lg border border-line" />
        )}
      </div>
    </Sheet>
  )
}

const IMPORT_TYPES = [
  { id: 'auto', label: 'Auto-detect' },
  { id: 'curl', label: 'cURL' },
  { id: 'postman', label: 'Postman collection' },
  { id: 'postman_env', label: 'Postman environment' },
  { id: 'http', label: 'JetBrains .http' },
  { id: 'reqbox', label: 'ReqBox backup' },
]

export function ImportDialog() {
  const open = useApp((s) => s.importDialogOpen)
  const setDialog = useApp((s) => s.setDialog)
  const newRequest = useApp((s) => s.newRequest)
  const loadAll = useApp((s) => s.loadAll)
  const toast = useApp((s) => s.toast)
  const setView = useApp((s) => s.setView)
  const [content, setContent] = useState('')
  const [type, setType] = useState('auto')
  const [fileName, setFileName] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)

  const close = () => {
    setDialog('import', false)
    setErr('')
  }

  const onFile = async (f: File | undefined) => {
    if (!f) return
    setFileName(f.name)
    setContent(await f.text())
  }

  const submit = async () => {
    setBusy(true)
    setErr('')
    try {
      const r = await api.import(content, type, fileName)
      if (r.request) {
        newRequest(r.request)
        toast('cURL imported into the request builder', 'success')
      } else {
        const parts: string[] = []
        for (const c of r.collections) parts.push(`collection “${c.name}” (${c.requests ?? 0} requests)`)
        for (const e of r.environments) parts.push(`environment “${e.name}”`)
        for (const p of r.proxies ?? []) parts.push(`proxy “${p.name}”`)
        toast(parts.length ? `Imported ${parts.join(', ')}` : 'Import complete', 'success')
        await loadAll()
        setView(r.collections.length ? 'collections' : r.environments.length ? 'envs' : 'more')
      }
      setContent('')
      setFileName('')
      close()
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet
      open={open}
      onClose={close}
      title="Import"
      wide
      footer={
        <>
          <button className="btn-ghost" onClick={close}>
            Cancel
          </button>
          <button className="btn-primary" disabled={busy || !content.trim()} onClick={submit}>
            {busy && <Loader2 size={16} className="animate-spin" />} Import
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-xs text-muted">
          Paste a cURL command, Postman v2.1 collection or environment JSON, a JetBrains .http file, or a ReqBox backup — or pick a file.
        </p>
        <div className="flex gap-2">
          <select className="field-sm flex-1" value={type} onChange={(e) => setType(e.target.value)} aria-label="Import type">
            {IMPORT_TYPES.map((t) => (
              <option key={t.id} value={t.id}>
                {t.label}
              </option>
            ))}
          </select>
          <button className="btn-outline" onClick={() => fileRef.current?.click()}>
            <FileUp size={16} /> File
          </button>
          <input
            ref={fileRef}
            type="file"
            accept=".json,.http,.rest,.txt,.sh,application/json,text/plain"
            className="hidden"
            onChange={(e) => onFile(e.target.files?.[0])}
          />
        </div>
        {fileName && <p className="mono truncate text-xs text-muted">{fileName}</p>}
        <textarea
          className="field mono h-[40dvh] resize-none text-[13px]"
          placeholder={"curl 'https://api.example.com/users' -H 'Accept: application/json'"}
          value={content}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          onChange={(e) => setContent(e.target.value)}
        />
        {err && <p className="text-sm text-danger">{err}</p>}
      </div>
    </Sheet>
  )
}
