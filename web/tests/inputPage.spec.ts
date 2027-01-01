import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { errorResponse, jsonResponse, stubFetch, type RouteStub } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions, runningRunBody, stubInteractionsConfirm, trialBody } from './m2helpers'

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

  it('试算 409 JOB_BUSY：确认后定位进行中 run 并跳详情', async () => {
    stub = stubFetch([
      ...resultsRoutes(),
      { method: 'POST', url: '/trials', respond: () => errorResponse(409, 'JOB_BUSY', '存在进行中的任务') },
      { method: 'GET', url: 'runs?limit=100', status: 200, body: { items: [runningRunBody('r-live')] } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm(null, true)
    const { wrapper, router } = await mountInput()
    await wrapper.find('[data-testid="trial-run"]').trigger('click')
    await flushPromises()
    expect(stub.calls.some((c) => c.method === 'GET' && c.url.includes('runs?limit=100'))).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/sync/r-live')
  })

  it('写入 409 JOB_BUSY 优先于 TRIAL_STALE：弹查看当前任务并跳详情', async () => {
    stub = stubFetch([
      ...resultsRoutes(),
      { method: 'POST', url: '/sync-runs', respond: () => errorResponse(409, 'JOB_BUSY', '存在进行中的任务') },
      { method: 'GET', url: 'runs?limit=100', status: 200, body: { items: [runningRunBody('r-live')] } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm('ymall-test', true)
    const { wrapper, router } = await mountInput()
    await wrapper.find('[data-testid="write-now"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/sync/r-live')
    // JOB_BUSY 请求只发一次，未走 TRIAL_STALE 的提示分支。
    expect(stub.calls.filter((c) => c.method === 'POST' && c.url.includes('/sync-runs'))).toHaveLength(1)
  })

  it('写入内容页签提供复制实体/关系 JSON 与键含义、生效配置折叠区', async () => {
    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    Object.defineProperty(window.navigator, 'clipboard', { value: { writeText }, configurable: true })
    stub = stubFetch([...resultsRoutes(), ...m2Routes()])
    const { wrapper } = await mountInput()
    await wrapper.find('[data-testid="copy-entities-json"]').trigger('click')
    await flushPromises()
    await wrapper.find('[data-testid="copy-relations-json"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledTimes(2)
    const entityCopy = JSON.parse(String(writeText.mock.calls[0]?.[0])) as { entities: unknown[]; note: string }
    expect(entityCopy.entities.length).toBeGreaterThan(0)
    expect(entityCopy.note).toContain('未写入 uModel')
    const relationCopy = JSON.parse(String(writeText.mock.calls[1]?.[0])) as { relations: unknown[] }
    expect(relationCopy.relations.length).toBeGreaterThan(0)
    // 折叠区存在（默认收起）：键含义 + 最终生效的配置（保存值）。
    expect(wrapper.find('[data-testid="payload-keys-help"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="payload-configs-help"]').exists()).toBe(true)
  })

  it('试算结果读取触顶时显示「数据超过读取上限」警示', async () => {
    stub = stubFetch([
      { method: 'GET', url: 'runs/tr-1/results', respond: () => jsonResponse(200, { items: [{ __entity_type__: 'aiops.application', __entity_id__: 'e-1' }], planned: true, next_cursor: 'next' }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountInput()
    await flushPromises()
    const alert = wrapper.find('[data-testid="results-truncated"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('数据超过读取上限，仅显示部分数据')
  })

  it('仅 entities 触顶时警示仍在（并发读取累积置位，后完成的 relations 不覆盖标记）', async () => {
    let relationsPages = 0
    stub = stubFetch([
      { method: 'GET', url: 'runs/tr-1/results', respond: (call) => {
        if (call.url.includes('part=relations')) {
          // 与 entities 同轮数（20 页）：前 19 页带游标、末页正常取完（不触顶）。
          relationsPages += 1
          return relationsPages >= 20
            ? jsonResponse(200, { items: [{ __relation_type__: 'belongs_to', __src_entity_id__: 'a', __dest_entity_id__: 'b' }], planned: true })
            : jsonResponse(200, { items: [], planned: true, next_cursor: 'next' })
        }
        // entities 每页都带游标：触顶（20 页上限）。
        return jsonResponse(200, { items: [{ __entity_type__: 'aiops.application', __entity_id__: 'e-1' }], planned: true, next_cursor: 'next' })
      } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountInput()
    await flushPromises()
    // entities 触顶、relations 正常取完：累积置位保证警示不被后完成的 relations 覆盖为 false。
    expect(wrapper.find('[data-testid="results-truncated"]').exists()).toBe(true)
  })
})
