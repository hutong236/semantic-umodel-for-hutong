import { vi } from 'vitest'

export interface ResponseLike {
  status: number
  ok: boolean
  headers: { get(name: string): string | null }
  text: () => Promise<string>
}

export interface RecordedCall {
  method: string
  url: string
  headers: Record<string, string>
  body: unknown
}

export interface RouteStub {
  method?: string
  url: RegExp | string
  status?: number
  body?: unknown
  etag?: string
  /** 返回自定义响应；优先于 status/body。 */
  respond?: (call: RecordedCall) => ResponseLike
}

export function jsonResponse(status: number, body: unknown, etag?: string): ResponseLike {
  const headers = new Map<string, string>()
  if (etag) headers.set('etag', etag)
  return {
    status,
    ok: status >= 200 && status < 300,
    headers: { get: (name: string) => headers.get(name.toLowerCase()) ?? null },
    text: async () => JSON.stringify(body),
  }
}

/** 按路由顺序匹配的 fetch 桩，记录全部调用供断言。 */
export function stubFetch(routes: RouteStub[]): { calls: RecordedCall[]; restore: () => void } {
  const calls: RecordedCall[] = []
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = (init?.method ?? 'GET').toUpperCase()
    const headers: Record<string, string> = {}
    if (init?.headers) {
      const raw = init.headers as Record<string, string>
      for (const [key, value] of Object.entries(raw)) headers[key] = value
    }
    let body: unknown = undefined
    if (init?.body) {
      try {
        body = JSON.parse(String(init.body))
      } catch {
        body = String(init.body)
      }
    }
    const call: RecordedCall = { method, url, headers, body }
    calls.push(call)
    for (const route of routes) {
      if (route.method && route.method.toUpperCase() !== method) continue
      const matched = typeof route.url === 'string' ? url.includes(route.url) : route.url.test(url)
      if (!matched) continue
      if (route.respond) return route.respond(call)
      return jsonResponse(route.status ?? 200, route.body ?? {}, route.etag)
    }
    return jsonResponse(404, { code: 'NOT_FOUND', message: `no stub for ${method} ${url}`, request_id: 'test' })
  })
  vi.stubGlobal('fetch', fetchMock)
  return {
    calls,
    restore: () => vi.unstubAllGlobals(),
  }
}

/** 构造错误信封响应（03-api.md 第 5 节）。 */
export function errorResponse(status: number, code: string, message: string, details?: Record<string, unknown>): ResponseLike {
  return jsonResponse(status, { code, message, request_id: 'req-1', details })
}
