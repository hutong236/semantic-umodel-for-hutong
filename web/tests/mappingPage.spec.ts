import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions, modelBody, snapshotBody, stubInteractionsConfirm } from './m2helpers'

/** 映射配置页：三条件保存头逐项断言、412 细分文案、模型离线禁保存、428 重读。 */

async function mountMapping() {
  return mountSourcePage((await import('@/views/MappingView.vue')).default, '/sources/cmdb/mapping')
}

describe('映射配置页', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    resetM2Interactions()
    stubInteractionsConfirm(null)
  })
  afterEach(() => {
    if (stub) stub.restore()
    resetM2Interactions()
  })

  it('保存同时发送 If-Match、If-Model-Match、If-Snapshot-Match', async () => {
    const putBodies: Record<string, string>[] = []
    stub = stubFetch([
      {
        method: 'PUT',
        url: '/sources/cmdb/mapping',
        respond: (call) => {
          putBodies.push(call.headers)
          return jsonResponse(200, { revision: 13 }, '"13"')
        },
      },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    await wrapper.find('[data-testid="mapping-save"]').trigger('click')
    await flushPromises()
    expect(putBodies).toHaveLength(1)
    const headers = putBodies[0] ?? {}
    // 逐项断言三条件头（AC8）。
    expect(headers['If-Match']).toBe('"12"')
    expect(headers['If-Model-Match']).toBe(modelBody.fingerprint)
    expect(headers['If-Snapshot-Match']).toBe(snapshotBody.id)
    const draft = useSourceDraftStore()
    expect(draft.mappingConflict).toBe('')
    expect(draft.mappingRevision).toBe(13)
  })

  it('412 details.changed=model 时提示模型已更新、草稿保留', async () => {
    stub = stubFetch([
      { method: 'PUT', url: '/sources/cmdb/mapping', respond: () => errorResponse(412, 'REVISION_MISMATCH', '模型已变化，请重新读取后提交', { changed: 'model' }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    const draft = useSourceDraftStore()
    const before = JSON.stringify(draft.mapping)
    await wrapper.find('[data-testid="mapping-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="mapping-conflict"]').text()).toContain('模型已更新')
    expect(wrapper.find('[data-testid="mapping-conflict"]').text()).toContain('草稿已保留')
    // 不自动覆盖草稿。
    expect(JSON.stringify(draft.mapping)).toBe(before)
    expect(draft.savedMapping).not.toBeNull()
  })

  it('412 details.changed=snapshot 时提示原始数据已更新、请重新采集', async () => {
    stub = stubFetch([
      { method: 'PUT', url: '/sources/cmdb/mapping', respond: () => errorResponse(412, 'REVISION_MISMATCH', '原始数据已更新，请重新采集后提交', { changed: 'snapshot' }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    await wrapper.find('[data-testid="mapping-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="mapping-conflict"]').text()).toContain('原始数据已更新，请重新采集')
  })

  it('模型离线（cached=true）显示副本与读取时间并禁用保存', async () => {
    stub = stubFetch([
      { method: 'GET', url: '/model', respond: () => jsonResponse(200, { ...modelBody, cached: true, read_at: '2026-12-28T20:00:00Z' }, '"12"') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    expect(wrapper.find('[data-testid="model-offline"]').text()).toContain('上次读取的副本')
    expect(wrapper.find('[data-testid="model-offline"]').text()).toContain('不能保存')
    expect(wrapper.find('[data-testid="model-offline"]').text()).toContain('无法刷新')
    const save = wrapper.find('[data-testid="mapping-save"]')
    expect(save.attributes('disabled')).toBeDefined()
  })

  it('428 缺条件时自动重读修订并提示再次保存', async () => {
    stub = stubFetch([
      { method: 'PUT', url: '/sources/cmdb/mapping', respond: () => errorResponse(428, 'REVISION_REQUIRED', '缺少 If-Match 修订条件') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    await wrapper.find('[data-testid="mapping-save"]').trigger('click')
    await flushPromises()
    // 自动重读：mapping/model/snapshot 各多发一次 GET。
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('/sources/cmdb/mapping')).length).toBeGreaterThanOrEqual(2)
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('/model')).length).toBeGreaterThanOrEqual(2)
    // 草稿保留（重读只刷新条件与已保存值）。
    expect(useSourceDraftStore().mapping).not.toBeNull()
  })

  it('必填字段取不到值时校验阻止保存', async () => {
    stub = stubFetch([
      { method: 'GET', url: 'kind=devices', respond: () => jsonResponse(200, { items: [{ id: 54, cmdb_id: 'C-54', name: '电子商城', model_id: 22, model_name: '应用系统', model_category: 'marketing', status: 'online', field_values: {} }] }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    await wrapper.find('[data-testid="mapping-save"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="validation-errors"]').text()).toContain('app_code')
    // 未发出 PUT。
    expect(stub.calls.filter((c) => c.method === 'PUT' && c.url.includes('/mapping'))).toHaveLength(0)
  })
})
