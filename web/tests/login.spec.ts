import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createPinia, setActivePinia } from 'pinia'
import ElementPlus from 'element-plus'
import Login from '@/views/Login.vue'
import { errorResponse, jsonResponse, stubFetch } from './helpers'

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', name: 'login', component: Login },
      { path: '/settings/:tab', name: 'settings', component: { template: '<div />' } },
    ],
  })
}

async function mountLogin() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const router = makeRouter()
  await router.push('/login')
  await router.isReady()
  const wrapper = mount(Login, { global: { plugins: [pinia, router, ElementPlus] } })
  return { wrapper, router }
}

function fillInputs(wrapper: ReturnType<typeof mount>, login: string, password: string) {
  const inputs = wrapper.findAll('input')
  // el-input 渲染顺序：登录名、口令（type=password）。
  inputs[0].setValue(login)
  inputs[1].setValue(password)
}

describe('登录页', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    setActivePinia(createPinia())
  })
  afterEach(() => {
    if (stub) stub.restore()
  })

  it('登录成功后跳转到设置页', async () => {
    stub = stubFetch([
      {
        method: 'POST',
        url: '/api/v1/session',
        respond: () =>
          jsonResponse(200, {
            user: { id: 'u1', login: 'admin', role: 'admin', enabled: true, version: 1 },
            expires_at: '2027-01-02T00:00:00Z',
            csrf_token: 'csrf-1',
            active_target_id: 't-active',
          }),
      },
    ])
    const { wrapper, router } = await mountLogin()
    fillInputs(wrapper, 'admin', 'admin-pw')
    await wrapper.find('button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/settings/workspace')
  })

  it('登录失败保留输入并展示错误', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/api/v1/session', respond: () => errorResponse(401, 'INVALID_CREDENTIALS', '登录名或口令不正确') },
    ])
    const { wrapper, router } = await mountLogin()
    fillInputs(wrapper, 'admin', 'wrong-password')
    await wrapper.find('button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/login')
    const alert = wrapper.find('[role="alert"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('INVALID_CREDENTIALS')
    // 输入保留。
    const inputs = wrapper.findAll('input')
    expect((inputs[0].element as HTMLInputElement).value).toBe('admin')
    expect((inputs[1].element as HTMLInputElement).value).toBe('wrong-password')
  })
})
