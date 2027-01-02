import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mappingBody, mountSourcePage, resetM2Interactions } from './m2helpers'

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

  it('实体类型列三态：无任何已保存映射规则时全列显示「未映射」，不再显示「不转换」', async () => {
    // 后端对未保存过的映射回 200 {}（getConfigComponent），savedMapping 无实体条目 → 配置缺口。
    stub = stubFetch([
      { method: 'GET', url: '/sources/cmdb/mapping', status: 200, body: {}, etag: '"12"' },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    await flushPromises()
    const table = wrapper.find('[data-testid="catalog-table"]')
    expect(table.text()).toContain('未映射')
    expect(table.text()).not.toContain('不转换')
    // 草稿与已保存一致（均为空映射）：不显示未保存提示。
    expect(wrapper.find('[data-testid="mapping-dirty-note"]').exists()).toBe(false)
  })

  it('实体类型列三态：有已保存映射时按保存值计算——命中显示类型名、显式不转换显示「不转换」', async () => {
    // 模型 22 显式映射 application；模型 19 显式不转换（空类型）；无默认行。
    const explicitNoConvert = {
      ...mappingBody,
      entities: [
        { record: '22', entityType: 'application' },
        { record: '19', entityType: '' },
      ],
    }
    stub = stubFetch([
      { method: 'GET', url: '/sources/cmdb/mapping', status: 200, body: explicitNoConvert, etag: '"12"' },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    await flushPromises()
    const table = wrapper.find('[data-testid="catalog-table"]')
    // 设备 54（模型 22）→ application；设备 59（模型 19）→ 有意不转换。
    expect(table.text()).toContain('application')
    expect(table.text()).toContain('不转换')
    // 已保存映射无草稿修改：不显示提示。
    expect(wrapper.find('[data-testid="mapping-dirty-note"]').exists()).toBe(false)
  })

  it('映射草稿有未保存修改时显示提示，实体类型列仍按已保存配置计算', async () => {
    stub = stubFetch(m2Routes())
    const { wrapper } = await mountSourcePage((await import('@/views/CollectView.vue')).default, '/sources/cmdb/collect')
    const draft = useSourceDraftStore()
    expect(wrapper.find('[data-testid="mapping-dirty-note"]').exists()).toBe(false)
    // 草稿把默认实体类型改为 service（未保存）。
    draft.mapping = JSON.parse(
      JSON.stringify({
        ...mappingBody,
        entities: [
          { record: '22', entityType: 'application' },
          { record: '*', entityType: 'service' },
        ],
      }),
    )
    await flushPromises()
    const note = wrapper.find('[data-testid="mapping-dirty-note"]')
    expect(note.exists()).toBe(true)
    expect(note.text()).toContain('映射有未保存的修改，本列按已保存配置计算')
    // 列按已保存配置（默认行 resource）计算，不取草稿值 service。
    const table = wrapper.find('[data-testid="catalog-table"]')
    expect(table.text()).toContain('resource')
    expect(table.text()).not.toContain('service')
  })
})
