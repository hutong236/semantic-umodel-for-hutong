import { describe, expect, it, afterEach } from 'vitest'
import { ApiError, client, getWithETag, setCsrfToken, setUnauthorizedHandler, resetUnauthorizedHandler } from '@/api/client'
import { errorResponse, jsonResponse, stubFetch } from './helpers'

afterEach(() => {
  setCsrfToken(null)
  resetUnauthorizedHandler()
})

describe('api client', () => {
  it('解析错误信封为 ApiError', async () => {
    const stub = stubFetch([
      { method: 'POST', url: '/api/v1/session', respond: () => errorResponse(401, 'INVALID_CREDENTIALS', '登录名或口令不正确') },
    ])
    try {
      await expect(client.post('/session', { login: 'a', password: 'b' })).rejects.toMatchObject({
        status: 401,
        code: 'INVALID_CREDENTIALS',
        message: '登录名或口令不正确',
        requestId: 'req-1',
      })
    } finally {
      stub.restore()
    }
  })

  it('401 触发跳登录回调', async () => {
    const stub = stubFetch([
      { url: '/api/v1/targets', respond: () => errorResponse(401, 'LOGIN_REQUIRED', '未登录') },
    ])
    let redirected: string | null = null
    setUnauthorizedHandler(() => {
      redirected = '/login'
    })
    try {
      await expect(client.get('/targets')).rejects.toBeInstanceOf(ApiError)
      expect(redirected).toBe('/login')
    } finally {
      stub.restore()
    }
  })

  it('变更请求注入 CSRF 与 If-Match 头', async () => {
    setCsrfToken('csrf-token-1')
    const stub = stubFetch([
      {
        method: 'PUT',
        url: '/api/v1/targets/t1/settings',
        body: { revision: 5 },
        etag: '"5"',
      },
    ])
    try {
      const revision = await client.put<{ revision: number }>('/targets/t1/settings', { domain: 'aiops' }, '"4"')
      expect(revision.revision).toBe(5)
      expect(stub.calls[0].headers['X-CSRF-Token']).toBe('csrf-token-1')
      expect(stub.calls[0].headers['If-Match']).toBe('"4"')
    } finally {
      stub.restore()
    }
  })

  it('GET 请求不携带 CSRF 头，getWithETag 返回修订号', async () => {
    setCsrfToken('csrf-token-1')
    const stub = stubFetch([
      { url: '/api/v1/targets/t1', status: 200, body: { id: 't1', revision: 3 }, etag: '"3"' },
    ])
    try {
      const { data, etag } = await getWithETag<{ id: string }>('/targets/t1')
      expect(data.id).toBe('t1')
      expect(etag).toBe('"3"')
      expect(stub.calls[0].headers['X-CSRF-Token']).toBeUndefined()
    } finally {
      stub.restore()
    }
  })

  it('403/409/412 原样抛出，由调用方保留输入', async () => {
    const stub = stubFetch([
      { url: '/api/v1/x', respond: () => errorResponse(412, 'REVISION_MISMATCH', '修订号已变化', { target_id: 't1' }) },
    ])
    try {
      const err = await client.put('/x', {}).catch((e: unknown) => e)
      expect(err).toBeInstanceOf(ApiError)
      expect((err as ApiError).status).toBe(412)
      expect((err as ApiError).details).toEqual({ target_id: 't1' })
    } finally {
      stub.restore()
    }
  })

  it('204 无正文', async () => {
    const stub = stubFetch([
      { url: '/api/v1/session', method: 'DELETE', respond: () => jsonResponse(204, undefined) },
    ])
    try {
      await expect(client.delete('/session')).resolves.toBeUndefined()
    } finally {
      stub.restore()
    }
  })
})
