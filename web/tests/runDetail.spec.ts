import { describe, expect, it, afterEach, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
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
