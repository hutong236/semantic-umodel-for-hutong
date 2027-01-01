import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { NavigationGuardNext, RouteLocationNormalized } from 'vue-router'
import { guard } from '@/router'
import { useAuthStore, type SessionDTO } from '@/stores/auth'
import { errorResponse, stubFetch } from './helpers'

const session: SessionDTO = {
  user: { id: 'u1', login: 'admin', role: 'admin', enabled: true, version: 1 },
  expires_at: '2027-01-02T00:00:00Z',
  csrf_token: 'csrf-1',
  active_target_id: 't-active',
}

function route(path: string, requiresAuth: boolean): RouteLocationNormalized {
  return {
    fullPath: path,
    path,
    meta: { requiresAuth },
    query: {},
    params: {},
    hash: '',
    name: path,
    matched: [],
    redirectedFrom: undefined,
  } as unknown as RouteLocationNormalized
}

function nextSpy(): NavigationGuardNext & { calls: unknown[] } {
  const calls: unknown[] = []
  const fn = ((arg?: unknown) => {
    calls.push(arg)
  }) as NavigationGuardNext & { calls: unknown[] }
  fn.calls = calls
  return fn
}

describe('路由守卫', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    setActivePinia(createPinia())
  })
  afterEach(() => {
    if (stub) stub.restore()
    vi.restoreAllMocks()
  })

  it('无会话访问受保护路由跳登录', async () => {
    stub = stubFetch([
      { url: '/api/v1/session', respond: () => errorResponse(401, 'LOGIN_REQUIRED', '未登录') },
    ])
    const next = nextSpy()
    guard(route('/settings/users', true), route('/', false), next)
    await vi.waitFor(() => {
      expect(next.calls.length).toBe(1)
    })
    const arg = next.calls[0] as { name?: string; query?: Record<string, string> }
    expect(arg.name).toBe('login')
    expect(arg.query?.redirect).toBe('/settings/users')
  })

  it('有会话放行', async () => {
    stub = stubFetch([
      { url: '/api/v1/session', status: 200, body: session },
    ])
    const next = nextSpy()
    guard(route('/settings/users', true), route('/', false), next)
    await vi.waitFor(() => {
      expect(next.calls.length).toBe(1)
    })
    expect(next.calls[0]).toBeUndefined() // next() 无参数 = 放行
    const auth = useAuthStore()
    expect(auth.isLoggedIn).toBe(true)
  })

  it('公开路由不校验会话', () => {
    const next = nextSpy()
    guard(route('/login', false), route('/', false), next)
    expect(next.calls.length).toBe(1)
    expect(next.calls[0]).toBeUndefined()
  })
})
