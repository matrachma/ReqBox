import type {
  CollectionNode,
  Environment,
  ExecuteResult,
  HistoryEntry,
  HistorySummary,
  ImportResult,
  Proxy,
  ProxyInput,
  RequestSpec,
  SavedRequest,
  Variable,
} from './types'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

type UnauthorizedHandler = () => void
let onUnauthorized: UnauthorizedHandler = () => {}
export function setUnauthorizedHandler(fn: UnauthorizedHandler) {
  onUnauthorized = fn
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
    signal,
  })
  if (res.status === 204) return undefined as T
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    /* non-JSON */
  }
  if (!res.ok) {
    if (res.status === 401 && !path.startsWith('/api/auth/')) onUnauthorized()
    const msg = (data as { error?: string } | null)?.error || `${res.status} ${res.statusText}`
    throw new ApiError(res.status, msg)
  }
  return data as T
}

const get = <T>(p: string) => request<T>('GET', p)
const post = <T>(p: string, b?: unknown, s?: AbortSignal) => request<T>('POST', p, b ?? {}, s)
const put = <T>(p: string, b: unknown) => request<T>('PUT', p, b)
const del = (p: string) => request<void>('DELETE', p)

export const api = {
  health: () => get<{ status: string; version: string; pin: boolean }>('/api/health'),
  authStatus: () => get<{ pinRequired: boolean; authenticated: boolean }>('/api/auth/status'),
  login: (pin: string) => post<{ authenticated: boolean }>('/api/auth/login', { pin }),
  logout: () => post('/api/auth/logout'),

  execute: (
    body: { request: RequestSpec; requestId?: number | null; environmentId?: number | null },
    signal?: AbortSignal,
  ) => post<ExecuteResult>('/api/execute', body, signal),

  tree: () => get<CollectionNode[]>('/api/collections'),
  createCollection: (name: string) => post<{ id: number }>('/api/collections', { name }),
  updateCollection: (id: number, name: string, description = '') =>
    put(`/api/collections/${id}`, { name, description }),
  deleteCollection: (id: number) => del(`/api/collections/${id}`),

  createFolder: (collectionId: number, parentId: number | null, name: string) =>
    post<{ id: number }>('/api/folders', { collectionId, parentId, name }),
  updateFolder: (id: number, name: string, parentId: number | null) =>
    put(`/api/folders/${id}`, { name, parentId }),
  deleteFolder: (id: number) => del(`/api/folders/${id}`),

  getRequest: (id: number) => get<SavedRequest>(`/api/requests/${id}`),
  createRequest: (r: { collectionId: number; folderId: number | null; name: string; spec: RequestSpec }) =>
    post<SavedRequest>('/api/requests', r),
  updateRequest: (id: number, r: { collectionId: number; folderId: number | null; name: string; spec: RequestSpec }) =>
    put<SavedRequest>(`/api/requests/${id}`, r),
  deleteRequest: (id: number) => del(`/api/requests/${id}`),
  duplicateRequest: (id: number) => post<SavedRequest>(`/api/requests/${id}/duplicate`),

  environments: () => get<{ activeId: number | null; environments: Environment[] }>('/api/environments'),
  createEnvironment: (name: string, variables: Variable[] = []) =>
    post<Environment>('/api/environments', { name, variables }),
  updateEnvironment: (id: number, name: string, variables: Variable[]) =>
    put<Environment>(`/api/environments/${id}`, { name, variables }),
  deleteEnvironment: (id: number) => del(`/api/environments/${id}`),
  setActiveEnvironment: (id: number | null) => put('/api/environments/active', { id }),

  proxies: () => get<Proxy[]>('/api/proxies'),
  createProxy: (p: ProxyInput) => post<Proxy>('/api/proxies', p),
  updateProxy: (id: number, p: ProxyInput) => put<Proxy>(`/api/proxies/${id}`, p),
  deleteProxy: (id: number) => del(`/api/proxies/${id}`),
  defaultProxy: () => get<{ id: number | null }>('/api/proxies/default'),
  setDefaultProxy: (id: number | null) => put<{ id: number | null }>('/api/proxies/default', { id }),

  history: () => get<HistorySummary[]>('/api/history'),
  historyEntry: (id: number) => get<HistoryEntry>(`/api/history/${id}`),
  deleteHistory: (id: number) => del(`/api/history/${id}`),
  clearHistory: () => del('/api/history'),

  import: (content: string, type = 'auto', fileName = '') =>
    post<ImportResult>('/api/import', { content, type, fileName }),
  exportCode: (body: { request: RequestSpec; format: string; name?: string; resolve?: boolean }) =>
    post<{ code: string }>('/api/export/code', body),
}
