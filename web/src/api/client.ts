import type { paths } from './schema'

// OpenAPI 生成的路径类型（openapi-typescript，构建前由 gen:api 生成，产物不入库）。
export type ApiPaths = paths

export const API_BASE = '/api/v1'

/** 每次独立确认生成新幂等键（03-api.md 第 1 节：异步提交必须携带）。 */
export function newIdempotencyKey(): string {
  const c = globalThis.crypto as Crypto | undefined
  if (c && typeof c.randomUUID === 'function') return c.randomUUID()
  return `idem-${Date.now()}-${Math.random().toString(16).slice(2, 10)}`
}

/** 平台错误信封（03-api.md 第 5 节）。 */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly requestId: string
  readonly details: Record<string, unknown> | undefined

  constructor(status: number, code: string, message: string, requestId: string, details?: Record<string, unknown>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.requestId = requestId
    this.details = details
  }
}

export interface RequestOptions {
  body?: unknown
  ifMatch?: string
  query?: Record<string, string | number | undefined>
  /** 附加请求头（If-Model-Match、If-Snapshot-Match、Idempotency-Key 等）。 */
  headers?: Record<string, string>
}

type UnauthorizedHandler = () => void

let csrfToken: string | null = null
let unauthorizedHandler: UnauthorizedHandler = () => {
  window.location.assign('/login')
}

/** 会话/登出后注入或清除 CSRF 令牌。 */
export function setCsrfToken(token: string | null): void {
  csrfToken = token
}

/** 测试与路由层可替换 401 行为。 */
export function setUnauthorizedHandler(handler: UnauthorizedHandler): void {
  unauthorizedHandler = handler
}

export function resetUnauthorizedHandler(): void {
  unauthorizedHandler = () => {
    window.location.assign('/login')
  }
}

function buildUrl(path: string, query?: RequestOptions['query']): string {
  const url = `${API_BASE}${path}`
  if (!query) return url
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined) params.set(key, String(value))
  }
  const encoded = params.toString()
  return encoded ? `${url}?${encoded}` : url
}

function buildHeaders(method: string, ifMatch?: string, extra?: Record<string, string>): Record<string, string> {
  const headers: Record<string, string> = {}
  if (method !== 'GET' && method !== 'HEAD') {
    headers['Content-Type'] = 'application/json'
    // 除登录外所有变更请求携带 CSRF 令牌。
    if (csrfToken) headers['X-CSRF-Token'] = csrfToken
  }
  if (ifMatch) headers['If-Match'] = ifMatch
  if (extra) {
    for (const [key, value] of Object.entries(extra)) {
      if (value !== undefined && value !== '') headers[key] = value
    }
  }
  return headers
}

/** 单一请求入口：错误信封解析、401 跳登录、412/403/409 原样抛出由调用方保留输入。 */
export async function request<T>(method: string, path: string, options: RequestOptions = {}): Promise<T> {
  const url = buildUrl(path, options.query)
  const response = await fetch(url, {
    method,
    headers: buildHeaders(method, options.ifMatch, options.headers),
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
    credentials: 'same-origin',
  })
  if (response.status === 204) {
    return undefined as T
  }
  const payload: unknown = await parseBody(response)
  if (!response.ok) {
    const envelope = asEnvelope(payload)
    if (response.status === 401) {
      unauthorizedHandler()
    }
    throw new ApiError(
      response.status,
      envelope.code ?? 'INTERNAL',
      envelope.message ?? '请求失败',
      envelope.request_id ?? '',
      envelope.details,
    )
  }
  return payload as T
}

/** GET 并返回响应 ETag（双引号修订号），供 If-Match 更新与 412 后重读。 */
export async function getWithETag<T>(path: string, query?: RequestOptions['query']): Promise<{ data: T; etag: string | null }> {
  const response = await fetch(buildUrl(path, query), {
    method: 'GET',
    credentials: 'same-origin',
  })
  if (response.status === 401) {
    unauthorizedHandler()
  }
  const payload: unknown = await parseBody(response)
  if (!response.ok) {
    const envelope = asEnvelope(payload)
    throw new ApiError(response.status, envelope.code ?? 'INTERNAL', envelope.message ?? '请求失败', envelope.request_id ?? '', envelope.details)
  }
  return { data: payload as T, etag: response.headers.get('ETag') }
}

async function parseBody(response: Response): Promise<unknown> {
  const text = await response.text()
  if (!text) return undefined
  try {
    return JSON.parse(text)
  } catch {
    return { code: 'INVALID_JSON', message: '响应不是合法 JSON', request_id: '' }
  }
}

interface ErrorEnvelope {
  code?: string
  message?: string
  request_id?: string
  details?: Record<string, unknown>
}

function asEnvelope(payload: unknown): ErrorEnvelope {
  if (payload && typeof payload === 'object') return payload as ErrorEnvelope
  return {}
}

export const client = {
  get: <T>(path: string, query?: RequestOptions['query']) => request<T>('GET', path, { query }),
  getWithETag,
  post: <T>(path: string, body?: unknown, ifMatch?: string, headers?: Record<string, string>) =>
    request<T>('POST', path, { body, ifMatch, headers }),
  put: <T>(path: string, body: unknown, ifMatch?: string, headers?: Record<string, string>) =>
    request<T>('PUT', path, { body, ifMatch, headers }),
  patch: <T>(path: string, body: unknown, ifMatch?: string) => request<T>('PATCH', path, { body, ifMatch }),
  delete: <T>(path: string, ifMatch?: string) => request<T>('DELETE', path, { ifMatch }),
  setCsrfToken,
}
