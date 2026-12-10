export const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'] as const
export type Method = (typeof METHODS)[number]

export interface KV {
  key: string
  value: string
  enabled: boolean
  description?: string
}

export type AuthType = 'none' | 'bearer' | 'basic' | 'apikey' | 'snap'
export type SNAPMode = 'asymmetric' | 'symmetric'

export interface Auth {
  type: AuthType
  token?: string
  username?: string
  password?: string
  key?: string
  value?: string
  in?: 'header' | 'query'
  mode?: SNAPMode
  clientId?: string
  privateKey?: string
  clientSecret?: string
  accessToken?: string
  timestampOffset?: string
}

export interface MultipartField {
  key: string
  value: string // text value, or base64 file content
  type: 'text' | 'file'
  fileName?: string
  contentType?: string
  enabled: boolean
}

export type BodyMode = 'none' | 'json' | 'form' | 'multipart' | 'raw'

export interface Body {
  mode: BodyMode
  raw?: string
  contentType?: string
  form?: KV[]
  multipart?: MultipartField[]
}

export interface Options {
  timeoutMs: number
  followRedirects: boolean
  verifySSL: boolean
  proxy: string
}

export interface Extraction {
  source: 'body' | 'header' | 'status'
  path: string
  variable: string
  enabled: boolean
}

export interface RequestSpec {
  method: string
  url: string
  params: KV[]
  headers: KV[]
  auth: Auth
  body: Body
  options: Options
  extractions: Extraction[]
}

export interface Header {
  name: string
  value: string
}

export interface ResponseHeader {
  name: string
  value: string
}

export interface Timings {
  dns: number
  connect: number
  tls: number
  ttfb: number
  download: number
  total: number
}

export interface ExecResponse {
  status: number
  statusText: string
  proto: string
  headers: ResponseHeader[]
  body: string
  bodyEncoding: 'utf8' | 'base64'
  size: number
  headersSize: number
  truncated: boolean
  contentType: string
  url: string
  redirects: number
  remoteAddr?: string
  tlsVersion?: string
  timings: Timings
}

export interface ExtractResult {
  variable: string
  source: string
  path: string
  value: string
  ok: boolean
  error?: string
}

export interface SignatureHeader {
  name: string
  value: string
}

export interface SignatureWarning {
  path: string
  message: string
}

export interface SignatureTrace {
  mode: SNAPMode
  timestamp: string
  stringToSign: string
  bodyHash?: string
  minifiedBody?: string
  generatedHeaders: SignatureHeader[]
  warnings?: SignatureWarning[]
}

export interface ExecuteResult {
  response: ExecResponse | null
  error?: string
  proxy?: string
  resolvedUrl: string
  unresolved: string[]
  extracted: ExtractResult[]
  extractEnvironmentId?: number
  extractError?: string
  historyId?: number
  signature?: SignatureTrace
  sentHeaders?: Header[]
  sentBody?: Body
}

export interface RequestSummary {
  id: number
  name: string
  method: string
  url: string
  sortOrder: number
}

export interface FolderNode {
  id: number
  collectionId: number
  parentId: number | null
  name: string
  folders: FolderNode[]
  requests: RequestSummary[]
}

export interface CollectionNode {
  id: number
  name: string
  description: string
  folders: FolderNode[]
  requests: RequestSummary[]
}

export interface SavedRequest {
  id: number
  collectionId: number
  folderId: number | null
  name: string
  method: string
  url: string
  spec: RequestSpec
  createdAt: string
  updatedAt: string
}

export interface Variable {
  key: string
  value: string
  secret: boolean
  enabled: boolean
}

export interface Environment {
  id: number
  name: string
  variables: Variable[]
}

export interface HistorySummary {
  id: number
  requestId: number | null
  method: string
  url: string
  status: number
  durationMs: number
  size: number
  error: string
  proxy?: string
  createdAt: string
}

export interface HistoryEntry extends HistorySummary {
  request: RequestSpec
  response: ExecResponse | null
  signature?: SignatureTrace
}

export interface ImportResult {
  kind: string
  collections: { id: number; name: string; requests?: number }[]
  environments: { id: number; name: string }[]
  proxies?: { id: number; name: string }[]
  request?: RequestSpec
}

export interface Proxy {
  id: number
  name: string
  url: string
  username: string
  hasPassword: boolean
  createdAt?: string
}

export interface ProxyInput {
  name: string
  url: string
  username: string
  password?: string
}
