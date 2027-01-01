import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions } from './m2helpers'

/** 发现页：未配置→表单主体、逐项校验、测试连接不落库、采集失败保留旧快照标红原因。 */

describe('发现页', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    resetM2Interactions()
  })
  afterEach(() => {
    if (stub) stub.restore()
    resetM2Interactions()
  })

  it('未配置连接时主体为连接表单，非法地址给逐项校验文案', async () => {
    stub = stubFetch([
      { method: 'GET', url: '/sources/cmdb/connection', respond: () => errorResponse(404, 'NOT_FOUND', '来源尚未配置连接') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    expect(wrapper.find('[data-testid="connection-form"]').exists()).toBe(true)
    // 非法地址 → 逐项校验文案。
    await wrapper.find('[data-testid="conn-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="error-url"]').text()).toBe('请输入合法的 http 或 https 地址')
    // 未发出保存请求。
    expect(stub.calls.filter((c) => c.method === 'PUT')).toHaveLength(0)
  })

  it('已配置时主体为数据视图，密码只显示已设置掩码', async () => {
    stub = stubFetch(m2Routes())
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    expect(wrapper.find('[data-testid="snapshot-head"]').text()).toContain('数据时间')
    await wrapper.find('[data-testid="open-connection"]').trigger('click')
    await flushPromises()
    // el-dialog 内联渲染：密码框不显示明文，占位符为已设置掩码。
    const password = wrapper.find('[data-testid="connection-dialog"] input[data-testid="conn-password"]')
    expect(password.exists()).toBe(true)
    expect((password.element as HTMLInputElement).value).toBe('')
    expect((password.element as HTMLInputElement).getAttribute('placeholder') ?? '').toContain('已设置')
    expect(wrapper.text()).not.toContain('secret-pw')
  })

  it('测试连接只发 POST S/test，不保存连接', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sources/cmdb/test', status: 200, body: { ok: true, issues: [], latency_ms: 15 } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await wrapper.find('[data-testid="open-connection"]').trigger('click')
    await flushPromises()
    const urlInput = wrapper.find('[data-testid="connection-dialog"] input[data-testid="conn-url"]')
    expect(urlInput.exists()).toBe(true)
    await urlInput.setValue('http://cmdb.test')
    await wrapper.find('[data-testid="conn-test"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.method === 'POST' && c.url.includes('/test'))).toHaveLength(1)
    expect(stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/connection'))).toHaveLength(0)
    expect(wrapper.find('[data-testid="test-result"]').text()).toContain('连接成功')
  })

  it('测试连接失败显示失败的接口原因', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sources/cmdb/test', status: 200, body: { ok: false, issues: [{ level: 'error', code: 'CONNECTION_FAILED', message: 'GET /api/v1/devices 响应 503' }] } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await wrapper.find('[data-testid="open-connection"]').trigger('click')
    await flushPromises()
    const urlInput = wrapper.find('[data-testid="connection-dialog"] input[data-testid="conn-url"]')
    await urlInput.setValue('http://cmdb.test')
    await wrapper.find('[data-testid="conn-test"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="test-result"]').text()).toContain('503')
  })

  it('立即采集提交 202 后轮询至终态；失败时保留旧快照数据时间并标红原因', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sources/cmdb/collections', respond: () => jsonResponse(202, { run_id: 'rc-1', target_id: 't1', status: 'queued' }, '"13"') },
      {
        method: 'GET',
        url: 'runs/rc-1',
        respond: () =>
          jsonResponse(200, {
            id: 'rc-1', target_id: 't1', kind: 'collection', trigger_type: 'manual', status: 'failed', phase: 'collect',
            write_state: 'none', created_at: '2026-12-28T23:00:00Z', execution_revision: 12, error_code: 'SOURCE_FAILED',
            sources: [{ source: 'cmdb', generation: 1, ok: false, detail: { reason: 'cmdb: GET /devices 第 1 页响应 500' } }],
          }),
      },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    // 采集前页头显示旧快照数据时间。
    const headBefore = wrapper.find('[data-testid="snapshot-head"]').text()
    expect(headBefore).toContain('数据时间')
    await wrapper.find('[data-testid="collect-now"]').trigger('click')
    await flushPromises()
    // 终态（failed）：202 受理一次、轮询到失败原因并停止。
    const posts = stub.calls.filter((c) => c.method === 'POST' && c.url.includes('/collections'))
    expect(posts).toHaveLength(1)
    expect(posts[0].headers['Idempotency-Key']).toBeTruthy()
    expect(wrapper.find('[data-testid="collect-error"]').text()).toContain('SOURCE_FAILED')
    // 旧快照保留：页头仍是 snap-1 的数据时间（2026-12-28）。
    expect(wrapper.find('[data-testid="snapshot-head"]').text()).toBe(headBefore)
    // 七份数据页签带条数。
    expect(wrapper.text()).toContain('设备')
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('kind=devices')).length).toBeGreaterThanOrEqual(1)
  })
})
