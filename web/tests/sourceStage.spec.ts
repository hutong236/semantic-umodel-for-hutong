import { describe, expect, it, afterEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import ElementPlus from 'element-plus'
import StageNav from '@/components/StageNav.vue'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { errorResponse, jsonResponse, stubFetch } from './helpers'
import { m2Routes, mappingBody, modelBody, snapshotBody, target, trialBody } from './m2helpers'

/** 骨架状态：未采集置灰、指标随草稿实时更新、未保存注明、试算过期判定。 */

async function seededStore(overrides: Partial<Record<string, unknown>> = {}) {
  setActivePinia(createPinia())
  const draft = useSourceDraftStore()
  draft.targetId = target.id
  draft.workspace = target.workspace
  draft.environment = target.environment
  draft.targetRevision = target.revision
  draft.snapshot = { ...snapshotBody } as typeof snapshotBody
  draft.connection = { url: 'http://cmdb.test', auth: 'login', timeout_seconds: 20, retries: 3, options: {} }
  draft.connectionConfigured = true
  draft.selectionIds = [54]
  draft.savedSelectionIds = [54]
  draft.mapping = JSON.parse(JSON.stringify(mappingBody))
  draft.savedMapping = JSON.parse(JSON.stringify(mappingBody))
  draft.model = modelBody as never
  draft.latestTrial = trialBody() as never
  Object.assign(draft, overrides)
  return draft
}

async function mountNav(path = '/sources/cmdb/discover') {
  const { createRouter, createMemoryHistory } = await import('vue-router')
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/sources/cmdb/discover', component: { template: '<div />' } },
      { path: '/sources/cmdb/collect', component: { template: '<div />' } },
      { path: '/sources/cmdb/mapping', component: { template: '<div />' } },
      { path: '/sources/cmdb/input', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  return mount(StageNav, { global: { plugins: [router, ElementPlus] } })
}

describe('StageNav 与来源状态', () => {
  let stub: ReturnType<typeof stubFetch>
  afterEach(() => {
    if (stub) stub.restore()
  })

  it('未采集成功时后续三步置灰并提示先完成一次采集', async () => {
    await seededStore({ snapshot: null, latestTrial: null, selectionIds: [], savedSelectionIds: [], savedMapping: null, mapping: null })
    const wrapper = await mountNav()
    await flushPromises()
    const collect = wrapper.find('[data-testid="stage-collect"]')
    const input = wrapper.find('[data-testid="stage-input"]')
    expect(collect.classes()).toContain('disabled')
    expect(input.classes()).toContain('disabled')
    expect(collect.attributes('title')).toContain('先完成一次采集')
    expect(wrapper.find('[data-testid="stage-discover"]').classes()).not.toContain('disabled')
  })

  it('阶段指标随草稿实时更新且未保存时注明', async () => {
    const draft = await seededStore()
    const wrapper = await mountNav()
    await flushPromises()
    const collect = wrapper.find('[data-testid="stage-collect"]')
    expect(collect.text()).toContain('已选 1')
    // 勾选变化（草稿）→ 指标实时更新 + 未保存注明出现。
    draft.selectionIds = [54, 59]
    await flushPromises()
    expect(collect.text()).toContain('已选 2')
    const note = wrapper.find('[data-testid="unsaved-note"]')
    expect(note.text()).toBe('按未保存的修改计算')
    // 恢复已保存值后注明消失。
    draft.selectionIds = [54]
    await flushPromises()
    expect(wrapper.find('[data-testid="unsaved-note"]').exists()).toBe(false)
  })

  it('输入步：还没有试算 / 试算过期 / 可写入 三态', async () => {
    const draft = await seededStore({ latestTrial: null })
    let wrapper = await mountNav()
    await flushPromises()
    expect(wrapper.find('[data-testid="stage-input"]').text()).toContain('还没有试算')

    // 试算引用旧快照（snap-old）→ 已过期。
    draft.latestTrial = trialBody({ sources: [{ source: 'cmdb', generation: 1, snapshot_id: 'snap-old', ok: true }] }) as never
    await flushPromises()
    wrapper = await mountNav()
    expect(wrapper.find('[data-testid="stage-input"]').text()).toContain('试算已过期')

    // 试算资格满足且快照一致 → 可写入。
    draft.latestTrial = trialBody() as never
    draft.selectionIds = [54]
    draft.savedSelectionIds = [54]
    await flushPromises()
    wrapper = await mountNav()
    expect(wrapper.find('[data-testid="stage-input"]').text()).toContain('可写入')
  })

  it('bootstrap 汇聚目标、连接、快照与配置；快照缺失时 hasSnapshot=false', async () => {
    // 覆盖路由放在基线之前（stubFetch 按数组顺序首次命中）。
    stub = stubFetch([
      { method: 'GET', url: '/sources/cmdb/snapshot', respond: () => errorResponse(404, 'NOT_FOUND', '来源尚未采集') },
      ...m2Routes(),
    ])
    setActivePinia(createPinia())
    const draft = useSourceDraftStore()
    await draft.bootstrap()
    expect(draft.targetId).toBe('t1')
    expect(draft.workspace).toBe('ymall-test')
    expect(draft.connectionConfigured).toBe(true)
    expect(draft.hasSnapshot).toBe(false)
    expect(draft.selectionDirty).toBe(false)
  })

  it('bootstrap 响应 ETag 缓存为保存条件（If-Match 来源）', async () => {
    stub = stubFetch([
      { method: 'GET', url: '/sources/cmdb/selection', respond: () => jsonResponse(200, { include_device_ids: [54, 59] }, '"12"') },
      ...m2Routes(),
    ])
    setActivePinia(createPinia())
    const draft = useSourceDraftStore()
    await draft.bootstrap()
    expect(draft.selectionETag).toBe('"12"')
    expect(draft.savedSelectionIds).toEqual([54, 59])
  })

  it('bootstrap 子加载失败不再吞错：失败原因写入 bootstrapError（用户可见）', async () => {
    // selection/mapping 读取失败，其余子加载正常。
    stub = stubFetch([
      { method: 'GET', url: '/sources/cmdb/selection', respond: () => errorResponse(500, 'INTERNAL', '存储暂时不可用') },
      { method: 'GET', url: '/sources/cmdb/mapping', respond: () => errorResponse(500, 'INTERNAL', '映射配置读取失败') },
      ...m2Routes(),
    ])
    setActivePinia(createPinia())
    const draft = useSourceDraftStore()
    await draft.bootstrap()
    expect(draft.targetId).toBe('t1')
    expect(draft.bootstrapError).toContain('部分共享状态加载失败')
    expect(draft.bootstrapError).toContain('存储暂时不可用')
    expect(draft.bootstrapError).toContain('映射配置读取失败')
  })
})
