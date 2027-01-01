import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions, modelBody, relationsBody, snapshotBody, stubInteractionsConfirm } from './m2helpers'

/** 映射配置页：三条件保存头逐项断言、412 细分文案、模型离线禁保存、428 重读、预览自动刷新。 */

async function mountMapping() {
  return mountSourcePage((await import('@/views/MappingView.vue')).default, '/sources/cmdb/mapping')
}

function previewBody(): Record<string, unknown> {
  return {
    counts: { entities: 1, skipped: 1, warnings: 0 },
    examples: [{ record: 'device:54', kind: 'application', key: 'cmdb:54', fields: { app_code: 'mall' } }],
    issues: [],
  }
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

  it('进入预览页签自动预览，草稿变化 800ms 后自动刷新，手动按钮仍可用', async () => {
    let previews = 0
    stub = stubFetch([
      { method: 'POST', url: '/sources/cmdb/preview', respond: () => {
        previews += 1
        return jsonResponse(200, previewBody())
      } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    expect(previews).toBe(0)
    vi.useFakeTimers()
    try {
      // 进入转换预览页签：首次进入立即自动预览一次。
      const tab = wrapper.findAll('.el-tabs__item').find((node) => node.text().includes('转换预览'))
      expect(tab).toBeDefined()
      await tab?.trigger('click')
      await vi.advanceTimersByTimeAsync(0)
      expect(previews).toBe(1)
      // 改草稿（实体映射）：debounce 800ms 后自动刷新，无需手动点击。
      const draft = useSourceDraftStore()
      const entry = draft.mapping?.entities.find((e) => e.record === '22')
      if (entry) entry.entityType = 'resource'
      await vi.advanceTimersByTimeAsync(800)
      expect(previews).toBe(2)
      // 手动「按当前草稿预览」仍可用。
      await wrapper.find('[data-testid="preview-run"]').trigger('click')
      await vi.advanceTimersByTimeAsync(0)
      expect(previews).toBe(3)
    } finally {
      vi.useRealTimers()
    }
  })

  it('转换预览顶部汇总含关系候选；records 触顶显示警示', async () => {
    stub = stubFetch([
      // kind=relations 每页带游标 → 触顶。
      { method: 'GET', url: 'kind=relations&', respond: () => jsonResponse(200, { items: relationsBody.items, next_cursor: 'next' }) },
      { method: 'POST', url: '/sources/cmdb/preview', status: 200, body: previewBody() },
      ...m2Routes(),
    ])
    const { wrapper } = await mountMapping()
    await flushPromises()
    // 顶部汇总行（无需先预览）：实体候选 + 关系候选（客户端计算）。
    expect(wrapper.find('[data-testid="preview-counts"]').text()).toContain('关系候选')
    // relations 读取触顶（50 页）警示可见。
    const alert = wrapper.find('[data-testid="records-truncated"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('数据超过读取上限')
  })

  it('关系候选逐对校验：「不转换」端点与端点组合不合法的设备对不计入', async () => {
    stub = stubFetch([...m2Routes()])
    const { wrapper } = await mountMapping()
    const counts = (): string => wrapper.find('[data-testid="preview-counts"]').text()
    // 基线：contains→contains 已映射，但关系 118 的终点 59 不在采集勾选范围（[54]）→ 不计入。
    expect(counts()).toContain('关系候选 0')
    const draft = useSourceDraftStore()
    // 两端都勾选后逐对校验：54（应用）→ 59（资源）不是 contains 的合法端点组合
    // （模型里 contains 只有 应用→服务），类型级合法不应多计 → 仍 0。
    draft.selectionIds = [54, 59]
    await flushPromises()
    expect(counts()).toContain('关系候选 0')
    // 映射改为 runs_on：应用→资源是模型里 runs_on 的合法组合 → 计入 1。
    const rel = draft.mapping?.relations.find((r) => r.from === 'contains')
    if (rel) rel.type = 'runs_on'
    await flushPromises()
    expect(counts()).toContain('关系候选 1')
    // 默认行改「不转换」：59 不产生实体候选，关系随之跳过 → 回落 0。
    const dflt = draft.mapping?.entities.find((e) => e.record === '*')
    if (dflt) dflt.entityType = ''
    await flushPromises()
    expect(counts()).toContain('关系候选 0')
  })
})
