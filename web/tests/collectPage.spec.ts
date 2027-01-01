import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions } from './m2helpers'

describe('采集配置页', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    resetM2Interactions()
  })
  afterEach(() => {
    if (stub) stub.restore()
    resetM2Interactions()
  })

  it('空选择保存被前端阻止且不发出请求', async () => {
    stub = stubFetch(m2Routes())
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    const draft = useSourceDraftStore()
    draft.selectionIds = []
    await flushPromises()
    await wrapper.find('[data-testid="selection-save"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/selection'))).toHaveLength(0)
  })

  it('保存携带 If-Match（目标修订）并在成功后给出去映射/去试算入口', async () => {
    stub = stubFetch([
      ...m2Routes(),
      { method: 'PUT', url: '/sources/cmdb/selection', status: 200, body: { revision: 13 }, etag: '"13"' },
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    // 勾选 54、59 两台。
    await wrapper.find('[data-testid="select-54"]').find('input').setValue(true)
    await wrapper.find('[data-testid="select-59"]').find('input').setValue(true)
    await flushPromises()
    await wrapper.find('[data-testid="selection-save"]').trigger('click')
    await flushPromises()
    const puts = stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/selection'))
    expect(puts).toHaveLength(1)
    expect(puts[0].headers['If-Match']).toBe('"12"')
    expect(puts[0].body).toEqual({ include_device_ids: [54, 59] })
    expect(wrapper.find('[data-testid="saved-banner"]').text()).toContain('已保存，共 2 台')
    expect(wrapper.find('[data-testid="go-mapping"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="go-input"]').exists()).toBe(true)
  })

  it('412 时草稿保留并展示服务端版本差异', async () => {
    // 覆盖路由放在基线之前（stubFetch 按数组顺序首次命中）。
    stub = stubFetch([
      {
        method: 'PUT',
        url: '/sources/cmdb/selection',
        respond: () => errorResponse(412, 'REVISION_MISMATCH', '修订号已变化', { changed: 'revision' }),
      },
      { method: 'GET', url: '/sources/cmdb/selection', respond: () => jsonResponse(200, { include_device_ids: [59] }, '"14"') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    const draft = useSourceDraftStore()
    // 草稿勾选 54（本地修改），服务端已改为 [59]。
    draft.selectionIds = [54]
    await flushPromises()
    await wrapper.find('[data-testid="selection-save"]').trigger('click')
    await flushPromises()
    // 草稿保留。
    expect(draft.selectionIds).toEqual([54])
    // 差异提示展示服务端版本。
    const diff = wrapper.find('[data-testid="server-diff"]')
    expect(diff.text()).toContain('服务端当前勾选 1 台')
    expect(diff.text()).toContain('59')
  })

  it('records 读取触顶（50 页仍有游标）时显示「数据超过读取上限」警示', async () => {
    // kind=devices 每页都带 next_cursor → 50 页读满仍未取完。
    stub = stubFetch([
      { method: 'GET', url: 'kind=devices', respond: () => jsonResponse(200, { items: [], next_cursor: 'next' }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    await flushPromises()
    const alert = wrapper.find('[data-testid="records-truncated"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('数据超过读取上限，仅显示部分数据')
  })
})
