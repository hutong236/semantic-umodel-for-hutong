import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions, runningRunBody, stubInteractionsConfirm } from './m2helpers'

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
    // 页头「上次采集用时」：最近成功采集 run 的 26 秒。
    expect(wrapper.find('[data-testid="snapshot-head"]').text()).toContain('上次采集用时 26 秒')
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

  it('已配置时修改用户名但密码留空：阻止提交并提示需同时输入密码', async () => {
    stub = stubFetch(m2Routes())
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await wrapper.find('[data-testid="open-connection"]').trigger('click')
    await flushPromises()
    await wrapper.find('[data-testid="connection-dialog"] input[data-testid="conn-username"]').setValue('new-admin')
    // 密码留空（保持不变语义），点保存。
    await wrapper.find('[data-testid="connection-dialog"] [data-testid="conn-save"]').trigger('click')
    await flushPromises()
    // 连接与凭据都不发出 PUT（用户名改动不被静默丢弃）。
    expect(stub.calls.filter((c) => c.method === 'PUT')).toHaveLength(0)
    expect(wrapper.find('[data-testid="connection-dialog"] [data-testid="error-password"]').text()).toContain('修改用户名需同时输入密码')
  })

  it('已配置时仅密码留空且用户名未变：保持凭据不变（跳过凭据 PUT）', async () => {
    stub = stubFetch([
      { method: 'PUT', url: '/sources/cmdb/connection', status: 200, body: { revision: 13 }, etag: '"13"' },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await wrapper.find('[data-testid="open-connection"]').trigger('click')
    await flushPromises()
    await wrapper.find('[data-testid="connection-dialog"] [data-testid="conn-save"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/connection'))).toHaveLength(1)
    expect(stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/credentials'))).toHaveLength(0)
  })

  it('立即采集 409 JOB_BUSY：确认后经 GET P/runs 定位进行中 run 并跳详情', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sources/cmdb/collections', respond: () => errorResponse(409, 'JOB_BUSY', '存在进行中的任务') },
      { method: 'GET', url: 'runs?limit=100', status: 200, body: { items: [runningRunBody('r-live')] } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm(null, true)
    const { wrapper, router } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await wrapper.find('[data-testid="collect-now"]').trigger('click')
    await flushPromises()
    // 定位请求发出（无 kind 过滤的 GET P/runs?limit=100）并跳到进行中的运行详情。
    expect(stub.calls.some((c) => c.method === 'GET' && c.url.includes('runs?limit=100'))).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/sync/r-live')
  })

  it('立即采集 409 JOB_BUSY：无可定位 run 时跳同步列表；取消确认则停留本页', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sources/cmdb/collections', respond: () => errorResponse(409, 'JOB_BUSY', '存在进行中的任务') },
      { method: 'GET', url: 'runs?limit=100', status: 200, body: { items: [] } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm(null, true)
    const { wrapper, router } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await wrapper.find('[data-testid="collect-now"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/sync')
    // 取消确认：停留本页且不发定位请求。
    stubInteractionsConfirm(null, false)
    await wrapper.find('[data-testid="collect-now"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('runs?limit=100'))).toHaveLength(1)
    expect(router.currentRoute.value.fullPath).toBe('/sync')
  })

  it('records 读取触顶（50 页仍有游标）时显示「数据超过读取上限」警示', async () => {
    // kind=devices 每页都带 next_cursor → 50 页读满仍未取完。
    stub = stubFetch([
      { method: 'GET', url: 'kind=devices', respond: () => jsonResponse(200, { items: [], next_cursor: 'next' }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await flushPromises()
    const alert = wrapper.find('[data-testid="records-truncated"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('数据超过读取上限，仅显示部分数据')
    // 定位请求读了 50 页。
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('kind=devices'))).toHaveLength(50)
  })

  it('设备页签展示采集范围只读列（是否在已保存采集配置）', async () => {
    stub = stubFetch(m2Routes())
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    await flushPromises()
    // 列头存在；已保存勾选 [54] → 54 是、59 否。
    expect(wrapper.text()).toContain('采集范围')
    const rows = wrapper.findAll('[data-testid="catalog-table"] .el-table__row')
    expect(rows.length).toBeGreaterThanOrEqual(2)
    expect(rows[0]?.text()).toContain('54')
    expect(rows[0]?.text()).toContain('是')
    expect(rows[1]?.text()).toContain('59')
    expect(rows[1]?.text()).toContain('否')
  })

  it('设备模型/模型分类页签有设备数列，关系类型页签有关系数列，关系详情含两端模型', async () => {
    stub = stubFetch([
      // m2Routes 未覆盖的 kinds（records 路由需在 snapshot 之前）。
      { method: 'GET', url: 'kind=device_models', status: 200, body: { items: [{ id: 22, name: '应用系统', code: 'app', category: 'marketing', fields: [{ name: 'app_code' }] }, { id: 19, name: 'K8s集群', code: 'k8s', category: 'k8s', fields: [] }] } },
      { method: 'GET', url: 'kind=category_tree', status: 200, body: { items: [{ code: 'marketing', name: '营销', children: [] }, { code: 'k8s', name: '容器', children: [] }] } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/DiscoverView.vue')).default, '/sources/cmdb/discover')
    async function switchTab(label: string): Promise<void> {
      const tab = wrapper.findAll('.el-tabs__item').find((node) => node.text().includes(label))
      await tab?.trigger('click')
      await flushPromises()
    }
    await switchTab('设备模型')
    expect(wrapper.text()).toContain('设备数')
    await switchTab('模型分类')
    expect(wrapper.text()).toContain('设备数')
    await switchTab('关系类型')
    expect(wrapper.text()).toContain('关系数')
    // 设备关系行详情：两端名称（模型）。
    await switchTab('设备关系')
    const row = wrapper.find('[data-testid="catalog-table"] .el-table__row')
    await row.trigger('click')
    await flushPromises()
    const drawer = wrapper.find('[data-testid="row-detail"]')
    expect(drawer.exists()).toBe(true)
    expect(drawer.text()).toContain('电子商城')
    expect(drawer.text()).toContain('应用系统')
    expect(drawer.text()).toContain('jm-poc')
  })
})
