import { describe, expect, it, afterEach, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import { jsonResponse, stubFetch, errorResponse } from './helpers'
import { m2Routes, mountSourcePage } from './m2helpers'

/** 运行详情/列表：partial 与 unknown 文案区分、readback 呈现、离页停止轮询。 */

function runBody(status: string, writeState: string, summary: Record<string, unknown>): Record<string, unknown> {
  return {
    id: 'r-9', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
    trigger_type: 'manual', kind: 'sync', status, phase: 'finish', write_state: writeState,
    created_at: '2026-12-31T12:00:00Z', finished_at: '2026-12-31T12:00:32Z', execution_revision: 12,
    summary,
  }
}

async function mountRunDetail() {
  return mountSourcePage((await import('@/views/RunDetailView.vue')).default, '/sync/r-9')
}

/** 假定时器下挂载（flushPromises 依赖真实 setTimeout，这里用 advanceTimersByTimeAsync 冲刷微任务）。 */
async function mountRunDetailFakeTimers() {
  setActivePinia(createPinia())
  const component = (await import('@/views/RunDetailView.vue')).default
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/sync/:runId', component }],
  })
  await router.push('/sync/r-9')
  await router.isReady()
  const wrapper = mount(component, { global: { plugins: [router, ElementPlus] } })
  await vi.advanceTimersByTimeAsync(0)
  await vi.advanceTimersByTimeAsync(0)
  return { wrapper, router }
}

describe('同步详情', () => {
  let stub: ReturnType<typeof stubFetch>
  afterEach(() => {
    if (stub) stub.restore()
  })

  it('partial 显示成功范围与失败点，不显示全量成功', async () => {
    stub = stubFetch([
      {
        method: 'GET',
        url: 'runs/r-9',
        respond: () =>
          jsonResponse(200, runBody('partial', 'partial', {
            planned_batches: 13, confirmed_batches: 10, confirmed_records: 1000, failed_seq: 11,
            entity_counts: { application: 1 }, error_code_note: '',
          }), '"12"'),
      },
      { method: 'GET', url: 'runs/r-9/steps', status: 200, body: { items: [] } },
      ...m2Routes(),
    ])
    const { wrapper } = await mountRunDetail()
    const banner = wrapper.find('[data-testid="banner-partial"]')
    expect(banner.exists()).toBe(true)
    expect(banner.text()).toContain('部分写入')
    expect(banner.text()).toContain('10/13')
    expect(banner.text()).toContain('第 11 批失败')
    expect(wrapper.find('[data-testid="banner-unknown"]').exists()).toBe(false)
  })

  it('unknown 优先于 partial 显示结果未知', async () => {
    stub = stubFetch([
      {
        method: 'GET',
        url: 'runs/r-9',
        respond: () =>
          jsonResponse(200, runBody('unknown', 'unknown', {
            planned_batches: 13, confirmed_batches: 10, confirmed_records: 1000, failed_seq: 11,
          }), '"12"'),
      },
      ...m2Routes(),
    ])
    const { wrapper } = await mountRunDetail()
    const banner = wrapper.find('[data-testid="banner-unknown"]')
    expect(banner.exists()).toBe(true)
    expect(banner.text()).toContain('结果未知')
    expect(banner.text()).toContain('不显示全量成功')
    expect(wrapper.find('[data-testid="banner-partial"]').exists()).toBe(false)
  })

  it('readback：mismatched 附差异清单；matched 显示一致', async () => {
    stub = stubFetch([
      {
        method: 'GET',
        url: 'runs/r-9',
        respond: () =>
          jsonResponse(200, runBody('succeeded', 'complete', {
            planned_batches: 2, confirmed_batches: 2, confirmed_records: 14,
            readback: {
              status: 'mismatched', planned_entities: 7, planned_relations: 7,
              readback_entities: 6, readback_relations: 7,
              missing_entities: ['0f597b3349a35192a0f5439db2fe0558'],
            },
          }), '"12"'),
      },
      ...m2Routes(),
    ])
    const { wrapper } = await mountRunDetail()
    const panel = wrapper.find('[data-testid="readback-mismatched"]')
    expect(panel.exists()).toBe(true)
    expect(panel.text()).toContain('不一致')
    expect(panel.find('[data-testid="readback-missing-entities"]').text()).toContain('0f597b3349a35192a0f5439db2fe0558')
    expect(panel.text()).toContain('计划实体 7 / 回读实体 6')
  })

  it('404/410 按错误码呈现（NOT_FOUND / OUTPUT_EXPIRED）', async () => {
    stub = stubFetch([
      { method: 'GET', url: 'runs/r-9', respond: () => errorResponse(410, 'OUTPUT_EXPIRED', '历史图已清理') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountRunDetail()
    await flushPromises()
    expect(wrapper.text()).toContain('OUTPUT_EXPIRED')
    expect(wrapper.text()).toContain('保留期')
  })

  it('运行中任务离页停止轮询（unmount 后不再发出 GET R）', async () => {
    stub = stubFetch([
      { method: 'GET', url: 'runs/r-9', respond: () => jsonResponse(200, runBody('running', 'none', {}), '"12"') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountRunDetail()
    expect(wrapper.find('[data-testid="polling-tag"]').exists()).toBe(true)
    const callsBefore = stub.calls.filter((c) => c.url.includes('runs/r-9')).length
    wrapper.unmount()
    await new Promise((resolve) => setTimeout(resolve, 20))
    const callsAfter = stub.calls.filter((c) => c.url.includes('runs/r-9')).length
    // 定时器间隔 2 秒：20ms 内不应有第二次查询。
    expect(callsAfter).toBe(callsBefore)
  })

  it('计划集读取触顶（10 页仍有游标）时显示「数据超过读取上限」警示', async () => {
    stub = stubFetch([
      { method: 'GET', url: 'runs/r-9/results', respond: () => jsonResponse(200, { items: [{ __entity_id__: 'e-1' }], planned: true, next_cursor: 'next' }) },
      { method: 'GET', url: 'runs/r-9', respond: () => jsonResponse(200, runBody('succeeded', 'complete', {}), '"12"') },
      ...m2Routes(),
    ])
    const { wrapper } = await mountRunDetail()
    // 切到写入（计划集）页签，点「检索」触发 loadResults（页签懒加载入口）。
    const tab = wrapper.findAll('.el-tabs__item').find((node) => node.text().includes('写入（计划集）'))
    await tab?.trigger('click')
    await flushPromises()
    await wrapper.find('[data-testid="results-load"]').trigger('click')
    await flushPromises()
    const alert = wrapper.find('[data-testid="results-truncated"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('数据超过读取上限，仅显示部分数据')
    // 读取上限 10 页。
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('runs/r-9/results'))).toHaveLength(10)
  })

  it('轮询失败单独呈现（poll-error），失败横幅不再拼接轮询错误', async () => {
    vi.useFakeTimers()
    let runGets = 0
    stub = stubFetch([
      {
        method: 'GET',
        url: 'runs/r-9',
        respond: () => {
          runGets += 1
          if (runGets === 1) return jsonResponse(200, runBody('running', 'none', {}), '"12"')
          if (runGets === 2) return errorResponse(503, 'STORE_UNAVAILABLE', '存储暂时不可用')
          return jsonResponse(200, runBody('failed', 'none', { note: 'x' }), '"12"')
        },
      },
      ...m2Routes(),
    ])
    try {
      const { wrapper } = await mountRunDetailFakeTimers()
      // 挂载后首次轮询（GET #2）失败：poll-error 警示单独出现，无 failedBanner。
      expect(wrapper.find('[data-testid="poll-error"]').text()).toContain('存储暂时不可用')
      expect(wrapper.find('[data-testid="banner-failed"]').exists()).toBe(false)
      // 退避后轮询到终态 failed：横幅只陈述 run 本身，错误警示随恢复消失。
      await vi.advanceTimersByTimeAsync(4000)
      expect(wrapper.find('[data-testid="poll-error"]').exists()).toBe(false)
      const banner = wrapper.find('[data-testid="banner-failed"]')
      expect(banner.exists()).toBe(true)
      expect(banner.text()).toContain('运行失败')
      expect(banner.text()).toContain('详见步骤与来源')
      expect(banner.text()).not.toContain('存储暂时不可用')
    } finally {
      vi.useRealTimers()
    }
  })
})

describe('同步列表结论', () => {
  let stub: ReturnType<typeof stubFetch>
  afterEach(() => {
    if (stub) stub.restore()
  })

  it('按 write_state 区分已写入/部分写入/结果未知', async () => {
    vi.useFakeTimers()
    stub = stubFetch([
      {
        method: 'GET',
        url: 'kind=sync&limit=100',
        respond: () =>
          jsonResponse(200, {
            items: [
              runBody('succeeded', 'complete', {}),
              runBody('partial', 'partial', { failed_seq: 11, planned_batches: 13, confirmed_batches: 10 }),
              runBody('unknown', 'unknown', {}),
            ],
          }),
      },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSourcePage((await import('@/views/SyncListView.vue')).default, '/sync')
    const text = wrapper.find('[data-testid="sync-table"]').text()
    expect(text).toContain('已写入')
    expect(text).toContain('部分写入')
    expect(text).toContain('结果未知')
    vi.useRealTimers()
  })
})
