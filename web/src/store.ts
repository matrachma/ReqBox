import { create } from 'zustand'
import { persist } from 'zustand/middleware'
import { api, ApiError, setUnauthorizedHandler } from './api'
import { cloneSpec, newSpec, normalizeSpec } from './lib/spec'
import type {
  CollectionNode,
  Environment,
  ExecuteResult,
  ExecResponse,
  HistorySummary,
  Proxy,
  RequestSpec,
} from './types'

export type View = 'request' | 'collections' | 'history' | 'envs' | 'more'

export interface Draft {
  id: number | null
  name: string
  collectionId: number | null
  folderId: number | null
  spec: RequestSpec
  saved: string // snapshot used for dirty detection
}

export interface Toast {
  id: number
  kind: 'info' | 'success' | 'error'
  text: string
}

const snapshot = (name: string, spec: RequestSpec) => JSON.stringify([name, spec])

function emptyDraft(): Draft {
  const spec = newSpec()
  return { id: null, name: 'Untitled request', collectionId: null, folderId: null, spec, saved: snapshot('Untitled request', spec) }
}

interface AppState {
  // auth
  locked: boolean
  pinEnabled: boolean
  // data
  tree: CollectionNode[]
  envs: Environment[]
  activeEnvId: number | null
  proxies: Proxy[]
  proxiesLoaded: boolean
  defaultProxyId: number | null
  history: HistorySummary[]
  // editor
  draft: Draft
  result: ExecuteResult | null
  resultSpec: RequestSpec | null
  sending: boolean
  abort: AbortController | null
  // ui
  view: View
  mobilePane: 'request' | 'response'
  saveDialogOpen: boolean
  exportDialogOpen: boolean
  importDialogOpen: boolean
  toasts: Toast[]

  setView: (v: View) => void
  setMobilePane: (p: 'request' | 'response') => void
  toast: (text: string, kind?: Toast['kind']) => void
  dismissToast: (id: number) => void
  setDialog: (d: 'save' | 'export' | 'import', open: boolean) => void

  init: () => Promise<void>
  loadAll: () => Promise<void>
  refreshTree: () => Promise<void>
  refreshEnvs: () => Promise<void>
  refreshProxies: () => Promise<void>
  refreshHistory: () => Promise<void>
  setActiveEnv: (id: number | null) => Promise<void>
  setDefaultProxy: (id: number | null) => Promise<void>

  updateSpec: (fn: (s: RequestSpec) => RequestSpec) => void
  setName: (name: string) => void
  newRequest: (spec?: RequestSpec) => void
  openRequest: (id: number) => Promise<void>
  openHistory: (id: number) => Promise<void>
  send: () => Promise<void>
  cancel: () => void
  save: () => Promise<void>
  saveAs: (name: string, collectionId: number, folderId: number | null) => Promise<void>
  onRequestDeleted: (id: number) => void
}

let toastSeq = 1

export function isDirty(d: Draft) {
  return snapshot(d.name, d.spec) !== d.saved
}

function errMsg(e: unknown) {
  return e instanceof Error ? e.message : String(e)
}

export const useApp = create<AppState>()(
  persist(
    (set, get) => ({
      locked: false,
      pinEnabled: false,
      tree: [],
      envs: [],
      activeEnvId: null,
      proxies: [],
      proxiesLoaded: false,
      defaultProxyId: null,
      history: [],
      draft: emptyDraft(),
      result: null,
      resultSpec: null,
      sending: false,
      abort: null,
      view: 'request',
      mobilePane: 'request',
      saveDialogOpen: false,
      exportDialogOpen: false,
      importDialogOpen: false,
      toasts: [],

      setView: (view) => set({ view }),
      setMobilePane: (mobilePane) => set({ mobilePane }),
      toast: (text, kind = 'info') => {
        const id = toastSeq++
        set((s) => ({ toasts: [...s.toasts.slice(-2), { id, kind, text }] }))
        setTimeout(() => get().dismissToast(id), kind === 'error' ? 5000 : 2500)
      },
      dismissToast: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
      setDialog: (d, open) =>
        set(d === 'save' ? { saveDialogOpen: open } : d === 'export' ? { exportDialogOpen: open } : { importDialogOpen: open }),

      init: async () => {
        setUnauthorizedHandler(() => set({ locked: true }))
        try {
          const st = await api.authStatus()
          set({ pinEnabled: st.pinRequired, locked: st.pinRequired && !st.authenticated })
          if (st.pinRequired && !st.authenticated) return
        } catch (e) {
          get().toast(`Cannot reach ReqBox server: ${errMsg(e)}`, 'error')
          return
        }
        await get().loadAll()
      },
      loadAll: async () => {
        await Promise.all([get().refreshTree(), get().refreshEnvs(), get().refreshProxies(), get().refreshHistory()])
      },
      refreshTree: async () => {
        try {
          set({ tree: await api.tree() })
        } catch (e) {
          if (!(e instanceof ApiError && e.status === 401)) get().toast(errMsg(e), 'error')
        }
      },
      refreshEnvs: async () => {
        try {
          const r = await api.environments()
          set({ envs: r.environments, activeEnvId: r.activeId })
        } catch (e) {
          if (!(e instanceof ApiError && e.status === 401)) get().toast(errMsg(e), 'error')
        }
      },
      refreshProxies: async () => {
        try {
          const [proxies, def] = await Promise.all([api.proxies(), api.defaultProxy()])
          set({ proxies, defaultProxyId: def.id, proxiesLoaded: true })
        } catch (e) {
          if (!(e instanceof ApiError && e.status === 401)) get().toast(errMsg(e), 'error')
        }
      },
      refreshHistory: async () => {
        try {
          set({ history: await api.history() })
        } catch {
          /* ignore */
        }
      },
      setActiveEnv: async (id) => {
        set({ activeEnvId: id })
        try {
          await api.setActiveEnvironment(id)
        } catch (e) {
          get().toast(errMsg(e), 'error')
          await get().refreshEnvs()
        }
      },
      setDefaultProxy: async (id) => {
        const prev = get().defaultProxyId
        set({ defaultProxyId: id })
        try {
          await api.setDefaultProxy(id)
        } catch (e) {
          set({ defaultProxyId: prev })
          get().toast(errMsg(e), 'error')
          await get().refreshProxies()
        }
      },

      updateSpec: (fn) => set((s) => ({ draft: { ...s.draft, spec: fn(s.draft.spec) } })),
      setName: (name) => set((s) => ({ draft: { ...s.draft, name } })),
      newRequest: (spec) => {
        const d = emptyDraft()
        if (spec) {
          d.spec = normalizeSpec(spec)
          d.saved = '' // imported but unsaved => dirty
        }
        set({ draft: d, result: null, resultSpec: null, view: 'request', mobilePane: 'request' })
      },
      openRequest: async (id) => {
        try {
          const r = await api.getRequest(id)
          const spec = normalizeSpec(r.spec)
          set({
            draft: { id: r.id, name: r.name, collectionId: r.collectionId, folderId: r.folderId, spec, saved: snapshot(r.name, spec) },
            result: null,
            resultSpec: null,
            view: 'request',
            mobilePane: 'request',
          })
        } catch (e) {
          get().toast(errMsg(e), 'error')
        }
      },
      openHistory: async (id) => {
        try {
          const h = await api.historyEntry(id)
          const spec = normalizeSpec(h.request)
          const d = emptyDraft()
          d.spec = spec
          d.name = h.url.replace(/^https?:\/\//, '').slice(0, 60) || 'History request'
          d.saved = snapshot(d.name, spec)
          const response = h.response as ExecResponse | null
          set({
            draft: d,
            result: {
              response,
              error: h.error || undefined,
              proxy: h.proxy || undefined,
              resolvedUrl: h.url,
              unresolved: [],
              extracted: [],
              historyId: h.id,
              signature: h.signature,
            },
            resultSpec: spec,
            view: 'request',
            mobilePane: response || h.error || h.signature ? 'response' : 'request',
          })
        } catch (e) {
          get().toast(errMsg(e), 'error')
        }
      },
      send: async () => {
        const { draft, sending } = get()
        if (sending) return
        if (!draft.spec.url.trim()) {
          get().toast('Enter a URL first', 'error')
          return
        }
        const abort = new AbortController()
        const sentSpec = cloneSpec(draft.spec)
        set({ sending: true, abort, mobilePane: 'response' })
        try {
          const result = await api.execute({ request: sentSpec, requestId: draft.id }, abort.signal)
          set({ result, resultSpec: sentSpec })
          if (result.extracted.length) {
            const ok = result.extracted.filter((x) => x.ok)
            if (result.extractError) get().toast(result.extractError, 'error')
            else if (ok.length) get().toast(`Set ${ok.map((x) => `{{${x.variable}}}`).join(', ')}`, 'success')
            void get().refreshEnvs()
          }
          void get().refreshHistory()
        } catch (e) {
          if ((e as Error).name === 'AbortError') {
            set({
              result: { response: null, error: 'Request cancelled', resolvedUrl: sentSpec.url, unresolved: [], extracted: [] },
              resultSpec: sentSpec,
            })
          } else {
            set({
              result: { response: null, error: errMsg(e), resolvedUrl: sentSpec.url, unresolved: [], extracted: [] },
              resultSpec: sentSpec,
            })
          }
        } finally {
          set({ sending: false, abort: null })
        }
      },
      cancel: () => get().abort?.abort(),
      save: async () => {
        const { draft } = get()
        if (draft.id == null || draft.collectionId == null) {
          set({ saveDialogOpen: true })
          return
        }
        try {
          const r = await api.updateRequest(draft.id, {
            collectionId: draft.collectionId,
            folderId: draft.folderId,
            name: draft.name,
            spec: draft.spec,
          })
          set((s) => ({ draft: { ...s.draft, saved: snapshot(r.name, s.draft.spec) } }))
          get().toast('Saved', 'success')
          void get().refreshTree()
        } catch (e) {
          if (e instanceof ApiError && e.status === 404) {
            set((s) => ({ draft: { ...s.draft, id: null }, saveDialogOpen: true }))
          } else get().toast(errMsg(e), 'error')
        }
      },
      saveAs: async (name, collectionId, folderId) => {
        const { draft } = get()
        const r = await api.createRequest({ collectionId, folderId, name, spec: cloneSpec(draft.spec) })
        set((s) => ({
          draft: { ...s.draft, id: r.id, name: r.name, collectionId, folderId, saved: snapshot(r.name, s.draft.spec) },
          saveDialogOpen: false,
        }))
        get().toast(`Saved to collection`, 'success')
        await get().refreshTree()
      },
      onRequestDeleted: (id) => {
        if (get().draft.id === id) set((s) => ({ draft: { ...s.draft, id: null, collectionId: null, folderId: null, saved: '' } }))
      },
    }),
    {
      name: 'reqbox-ui',
      version: 1,
      // Keep the work-in-progress request across reloads / Android tab kills.
      partialize: (s) => ({ draft: s.draft, view: s.view === 'more' ? 'request' : s.view }),
      merge: (persisted, current) => {
        const p = persisted as Partial<AppState> | undefined
        if (!p?.draft) return current
        return { ...current, ...p, draft: { ...p.draft, spec: normalizeSpec(p.draft.spec) } }
      },
    },
  ),
)

// --- dialogs (prompt / confirm / action sheet) ---

export interface SheetAction {
  label: string
  icon?: React.ReactNode
  danger?: boolean
  onSelect: () => void
}

interface DialogState {
  prompt: { title: string; value: string; placeholder?: string; resolve: (v: string | null) => void } | null
  confirm: { title: string; message?: string; danger?: boolean; resolve: (v: boolean) => void } | null
  actions: { title: string; actions: SheetAction[] } | null
}

export const useDialogs = create<DialogState>(() => ({ prompt: null, confirm: null, actions: null }))

export function promptText(title: string, value = '', placeholder?: string): Promise<string | null> {
  return new Promise((resolve) => useDialogs.setState({ prompt: { title, value, placeholder, resolve } }))
}

export function confirmAction(title: string, message?: string, danger = true): Promise<boolean> {
  return new Promise((resolve) => useDialogs.setState({ confirm: { title, message, danger, resolve } }))
}

export function showActions(title: string, actions: SheetAction[]) {
  useDialogs.setState({ actions: { title, actions } })
}
