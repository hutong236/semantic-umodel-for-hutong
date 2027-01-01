import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createPinia, setActivePinia } from 'pinia'
import ElementPlus from 'element-plus'
import App from '@/App.vue'
import Settings from '@/views/Settings.vue'
import { setInteractions, resetInteractions } from '@/views/settings-interactions'
import { errorResponse, jsonResponse, stubFetch } from './helpers'

const session = {
  user: { id: 'u1', login: 'admin', role: 'admin', enabled: true, version: 1 },
  expires_at: '2027-01-02T00:00:00Z',
  csrf_token: 'csrf-1',
  active_target_id: 't-b',
}

const targetA = {
  id: 't-a',
  endpoint: 'http://umodel.test',
  workspace: 'ymall-test',
  environment: 'prod',
  domain: 'aiops',
  formal: false,
  active: false,
  revision: 2,
  execution_revision: 2,
}
const targetB = { ...targetA, id: 't-b', workspace: 'ymall', formal: true, active: true }

const settingsBody = {
  domain: 'aiops',
  formal: false,
  batch_size: 100,
  history_retention_days: 90,
  enabled_sources: ['cmdb'],
  umodel_auth: 'none',
  umodel_timeout_seconds: 20,
  umodel_retries: 3,
}
const scheduleBody = { enabled: false, sync_interval_seconds: 300, sync_retry_count: 0, sync_retry_delay_seconds: 60 }
const credential = { configured: false }

function stubAll() {
  return stubFetch([
    { method: 'GET', url: '/targets?limit=100', status: 200, body: { items: [targetA, targetB] }, etag: '"7"' },
    { method: 'GET', url: '/targets/t-a/settings', status: 200, body: settingsBody, etag: '"2"' },
    { method: 'GET', url: '/targets/t-b/settings', status: 200, body: settingsBody, etag: '"1"' },
    { method: 'GET', url: '/targets/t-a/schedule', status: 200, body: scheduleBody, etag: '"2"' },
    { method: 'GET', url: '/targets/t-b/schedule', status: 200, body: scheduleBody, etag: '"1"' },
    { method: 'GET', url: '/credentials/umodel', status: 200, body: credential },
    { method: 'GET', url: '/credentials/', status: 200, body: credential },
    { method: 'GET', url: '/users?limit=100', status: 200, body: { items: [session.user] } },
  ])
}

/** BUG-5 起设置页入全局壳（AppShell）：顶栏 active-target/退出唯一，挂载改为含壳的 App harness；断言语义不变。 */
async function mountSettings() {
  setActivePinia(createPinia())
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', name: 'login', component: { template: '<div />' } },
      { path: '/settings/:tab', name: 'settings', component: Settings },
      { path: '/sources/cmdb/:stage', component: { template: '<div />' } },
      { path: '/sync/:runId?', component: { template: '<div />' } },
      { path: '/:pathMatch(.*)*', component: { template: '<div />' } },
    ],
  })
  await router.push('/settings/workspace')
  await router.isReady()
  const wrapper = mount(App, {
    global: { plugins: [router, createPinia(), ElementPlus] },
  })
  await flushPromises()
  return { wrapper, router }
}

describe('设置页', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    resetInteractions()
  })
  afterEach(() => {
    if (stub) stub.restore()
    resetInteractions()
  })

  it('顶栏显示活动目标', async () => {
    stub = stubAll()
    const { wrapper } = await mountSettings()
    const tag = wrapper.find('[data-testid="active-target"]')
    expect(tag.text()).toContain('ymall')
    expect(tag.text()).toContain('prod')
  })

  it('切换确认弹窗取消时不发送激活请求', async () => {
    stub = stubAll()
    const { wrapper } = await mountSettings()
    let confirmCalls = 0
    setInteractions({
      confirmSwitch: async () => {
        confirmCalls++
        return null
      },
    })
    const button = wrapper.findAll('button').find((b) => b.text().includes('切换到此目标'))
    expect(button).toBeDefined()
    await button!.trigger('click')
    await flushPromises()
    expect(confirmCalls).toBe(1)
    expect(stub.calls.filter((c) => c.url.includes('/activate'))).toHaveLength(0)
  })

  it('确认名称后携带 If-Match 发送激活请求', async () => {
    stub = stubAll()
    const { wrapper } = await mountSettings()
    setInteractions({
      confirmSwitch: async () => 'ymall-test',
    })
    const button = wrapper.findAll('button').find((b) => b.text().includes('切换到此目标'))
    await button!.trigger('click')
    await flushPromises()
    const activateCalls = stub.calls.filter((c) => c.url.includes('/activate'))
    expect(activateCalls).toHaveLength(1)
    expect(activateCalls[0].body).toEqual({ confirm_workspace: 'ymall-test' })
    expect(activateCalls[0].headers['If-Match']).toBe('"2"')
  })

  it('412 时重读 ETag 并保留输入提示', async () => {
    stub = stubAll()
    const { wrapper } = await mountSettings()
    // 保存设置第一次返回 412，重读后返回成功。
    let settingsPUT = 0
    let settingsGET = 0
    stub.restore()
    stub = stubFetch([
      { method: 'GET', url: '/targets?limit=100', status: 200, body: { items: [targetA, targetB] }, etag: '"7"' },
      { method: 'GET', url: '/targets/t-a/settings', status: 200, body: settingsBody, etag: '"2"' },
      { method: 'GET', url: '/targets/t-a/schedule', status: 200, body: scheduleBody, etag: '"2"' },
      { method: 'GET', url: '/targets/t-b/schedule', status: 200, body: scheduleBody, etag: '"1"' },
      { method: 'GET', url: '/credentials/', status: 200, body: credential },
      { method: 'GET', url: '/users?limit=100', status: 200, body: { items: [session.user] } },
      {
        method: 'PUT',
        url: '/targets/t-b/settings',
        respond: () => {
          settingsPUT++
          if (settingsPUT === 1) return errorResponse(412, 'REVISION_MISMATCH', '修订号已变化')
          return jsonResponse(200, { revision: 5 }, '"5"')
        },
      },
      {
        method: 'GET',
        url: '/targets/t-b/settings',
        respond: () => {
          settingsGET++
          return jsonResponse(200, settingsBody, '"4"')
        },
      },
    ])
    // 切到子系统页签。
    const tab = wrapper.findAll('.el-tabs__item').find((t) => t.text().includes('子系统与调度'))
    await tab!.trigger('click')
    await flushPromises()
    const saveButton = wrapper.findAll('button').find((b) => b.text().includes('保存设置'))
    await saveButton!.trigger('click')
    await flushPromises()
    expect(settingsPUT).toBe(1)
    expect(settingsGET).toBe(1) // 412 后重读 ETag
  })

  it('保存与删除凭据携带目标修订 If-Match 并按响应推进', async () => {
    // 凭据 GET 不返回 ETag；凭据写操作的 If-Match 必须是目标修订（"N"）。
    stub.restore()
    stub = stubFetch([
      { method: 'GET', url: '/targets?limit=100', status: 200, body: { items: [targetA, targetB] }, etag: '"7"' },
      { method: 'GET', url: '/targets/t-b/settings', status: 200, body: settingsBody, etag: '"1"' },
      { method: 'GET', url: '/targets/t-b/schedule', status: 200, body: scheduleBody, etag: '"1"' },
      { method: 'GET', url: '/credentials/umodel', status: 200, body: credential },
      { method: 'GET', url: '/credentials/', status: 200, body: credential },
      { method: 'GET', url: '/users?limit=100', status: 200, body: { items: [session.user] } },
      { method: 'PUT', url: '/targets/t-b/credentials/umodel', status: 200, body: { revision: 3 } },
      { method: 'DELETE', url: '/targets/t-b/credentials/umodel', status: 200, body: { revision: 4 } },
    ])
    const { wrapper } = await mountSettings()
    await wrapper.find('[data-testid="credential-username"]').setValue('svc')
    await wrapper.find('[data-testid="credential-password"]').setValue('p@ss')
    await wrapper.find('[data-testid="credential-save"]').trigger('click')
    await flushPromises()
    const puts = stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/credentials/umodel'))
    expect(puts).toHaveLength(1)
    // If-Match 是当前目标修订（targetB.revision=2），不是 undefined 或凭据 ETag。
    expect(puts[0].headers['If-Match']).toBe('"2"')
    expect(puts[0].body).toEqual({ username: 'svc', password: 'p@ss' })
    // 保存成功后刷新凭据状态与目标列表（修订已推进）。
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('/credentials/umodel')).length).toBeGreaterThanOrEqual(2)
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('/targets?limit=100')).length).toBeGreaterThanOrEqual(2)

    // 第二次保存使用上一次响应推进后的修订（"3"）作为 If-Match。
    await wrapper.find('[data-testid="credential-username"]').setValue('svc2')
    await wrapper.find('[data-testid="credential-password"]').setValue('p@ss2')
    await wrapper.find('[data-testid="credential-save"]').trigger('click')
    await flushPromises()
    const secondPuts = stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/credentials/umodel'))
    expect(secondPuts).toHaveLength(2)
    expect(secondPuts[1].headers['If-Match']).toBe('"3"')

    // 删除路径同样携带目标修订。
    await wrapper.find('[data-testid="credential-delete"]').trigger('click')
    await flushPromises()
    const deletes = stub.calls.filter((c) => c.method === 'DELETE' && c.url.includes('/credentials/umodel'))
    expect(deletes).toHaveLength(1)
    expect(deletes[0].headers['If-Match']).toBe('"3"')
  })
})
