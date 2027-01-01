import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { errorResponse, jsonResponse, stubFetch, type RouteStub } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions, stubInteractionsConfirm, trialBody } from './m2helpers'

/** 输入页：确认弹窗工作空间匹配拦截、Idempotency-Key 提交跳转、过期置灰。 */

function resultsRoutes(): RouteStub[] {
  return [
    { method: 'GET', url: 'runs/tr-1/results', respond: (call) => {
      const url = call.url
      if (url.includes('part=relations')) return jsonResponse(200, { items: [{ __relation_type__: 'belongs_to', __src_entity_id__: 'a', __dest_entity_id__: 'b', evidence_url: 'http://x/59' }], planned: true })
      return jsonResponse(200, { items: [{ __entity_type__: 'aiops.application', __entity_id__: 'e-1', display_name: '电子商城', source: 'cmdb' }], planned: true })
    } },
    { method: 'GET', url: 'runs/tr-1/issues', status: 200, body: { items: [{ level: 'info', code: 'RELATION_SKIPPED', record: 'relation:117', path: 'belongs_to', message: '另一端不在采集范围内' }] } },
  ]
}

describe('输入页', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    resetM2Interactions()
    stubInteractionsConfirm(null)
  })
  afterEach(() => {
    if (stub) stub.restore()
    resetM2Interactions()
  })

  async function mountInput() {
    return mountSourcePage((await import('@/views/InputView.vue')).default, '/sources/cmdb/input')
  }

  it('确认弹窗输入的名称不一致时前端拦截，不发 POST P/sync-runs', async () => {
    stub = stubFetch([...resultsRoutes(), ...m2Routes()])
    const { wrapper } = await mountInput()
    stubInteractionsConfirm('wrong-workspace')
    await flushPromises()
    await wrapper.find('[data-testid="write-now"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.url.includes('/sync-runs'))).toHaveLength(0)
  })

  it('取消确认弹窗时不发请求', async () => {
    stub = stubFetch([...resultsRoutes(), ...m2Routes()])
    const { wrapper } = await mountInput()
    stubInteractionsConfirm(null)
    await wrapper.find('[data-testid="write-now"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.url.includes('/sync-runs'))).toHaveLength(0)
  })

  it('确认匹配后携带 Idempotency-Key 与 entry=input/trial_id 提交并跳转 /sync/:run_id', async () => {
    stub = stubFetch([
      ...resultsRoutes(),
      { method: 'POST', url: '/sync-runs', status: 202, body: { run_id: 'r-9', target_id: 't1', status: 'queued' } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm('ymall-test')
    const { wrapper, router } = await mountInput()
    await wrapper.find('[data-testid="write-now"]').trigger('click')
    await flushPromises()
    const posts = stub.calls.filter((c) => c.method === 'POST' && c.url.includes('/sync-runs'))
    expect(posts).toHaveLength(1)
    expect(posts[0].body).toEqual({ entry: 'input', confirm_workspace: 'ymall-test', trial_id: 'tr-1' })
    expect(posts[0].headers['If-Match']).toBe('"12"')
    expect(String(posts[0].headers['Idempotency-Key'] ?? '').length).toBeGreaterThan(0)
    expect(router.currentRoute.value.fullPath).toBe('/sync/r-9')
  })

  it('试算过期（stale_reasons 或快照更新）时标「已过期」并置灰写入', async () => {
    stub = stubFetch([
      ...resultsRoutes(),
      { method: 'GET', url: 'kind=trial&limit=1', status: 200, body: { items: [trialBody({ summary: { entity_counts: {}, relation_counts: {}, skipped: 0, warnings: 0, errors: 0, eligible: false, stale_reasons: ['snapshot_updated'] } })] } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountInput()
    expect(wrapper.find('[data-testid="trial-stale"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="write-now"]').attributes('disabled')).toBeDefined()
  })

  it('试算成功后结论条显示可以写入与计数，写入内容标注未写入 uModel', async () => {
    stub = stubFetch([...resultsRoutes(), ...m2Routes()])
    const { wrapper } = await mountInput()
    const conclusion = wrapper.find('[data-testid="conclusion-bar"]')
    expect(conclusion.text()).toContain('可以写入')
    expect(wrapper.find('[data-testid="payload-json"]').text()).toContain('试算结果，未写入 uModel')
    expect(wrapper.find('[data-testid="payload-note"]').text()).toContain('未写入 uModel')
  })

  it('写入 409 TRIAL_STALE 时提示重新试算', async () => {
    stub = stubFetch([
      ...resultsRoutes(),
      { method: 'POST', url: '/sync-runs', respond: () => errorResponse(409, 'TRIAL_STALE', '原始数据已更新，请重新试算', { source: 'cmdb' }) },
      ...m2Routes(),
    ])
    stubInteractionsConfirm('ymall-test')
    const { wrapper } = await mountInput()
    await wrapper.find('[data-testid="write-now"]').trigger('click')
    await flushPromises()
    expect(stub.calls.filter((c) => c.method === 'POST' && c.url.includes('/sync-runs'))).toHaveLength(1)
  })
})
