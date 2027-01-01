import { describe, expect, it, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { errorResponse, jsonResponse, stubFetch, type RecordedCall } from './helpers'
import { m2Routes, mountSourcePage, resetM2Interactions, runningRunBody, stubInteractionsConfirm } from './m2helpers'

/** 同步列表：GET P/runs 游标分页取全、触顶警示、409 JOB_BUSY 打开当前任务。 */

function runRow(id: string, status = 'succeeded', writeState = 'complete'): Record<string, unknown> {
  return {
    id, target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
    trigger_type: 'manual', kind: 'sync', status, phase: 'finish', write_state: writeState,
    created_at: '2026-12-31T12:00:00Z', execution_revision: 12,
  }
}

describe('同步列表', () => {
  let stub: ReturnType<typeof stubFetch>
  beforeEach(() => {
    resetM2Interactions()
  })
  afterEach(() => {
    if (stub) stub.restore()
    resetM2Interactions()
  })

  async function mountSyncList() {
    return mountSourcePage((await import('@/views/SyncListView.vue')).default, '/sync')
  }

  it('列表走 cursor 分页取全量（两页数据合并渲染）', async () => {
    stub = stubFetch([
      {
        method: 'GET',
        url: 'kind=sync&limit=100',
        respond: (call: RecordedCall) => {
          // 第一页无游标返回 next_cursor；第二页带游标返回剩余数据。
          if (call.url.includes('cursor=')) {
            return jsonResponse(200, { items: [runRow('r-2', 'partial', 'partial')] })
          }
          return jsonResponse(200, { items: [runRow('r-1')], next_cursor: '2026-12-31:r-1' })
        },
      },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSyncList()
    const gets = stub.calls.filter((c) => c.method === 'GET' && c.url.includes('kind=sync'))
    expect(gets).toHaveLength(2)
    expect(gets[1]?.url).toContain('cursor=')
    // 两页数据合并渲染（结论单元格按 run id 定位断言）。
    expect(wrapper.find('[data-testid="sync-conclusion-r-1"]').text()).toContain('已写入')
    expect(wrapper.find('[data-testid="sync-conclusion-r-2"]').text()).toContain('部分写入')
    expect(wrapper.find('[data-testid="runs-truncated"]').exists()).toBe(false)
  })

  it('分页触顶（20 页仍有游标）时显示「数据超过读取上限」警示', async () => {
    stub = stubFetch([
      { method: 'GET', url: 'kind=sync&limit=100', respond: () => jsonResponse(200, { items: [runRow('r-1')], next_cursor: 'next' }) },
      ...m2Routes(),
    ])
    const { wrapper } = await mountSyncList()
    await flushPromises()
    const alert = wrapper.find('[data-testid="runs-truncated"]')
    expect(alert.exists()).toBe(true)
    expect(alert.text()).toContain('数据超过读取上限，仅显示部分数据')
    // 读取上限 20 页。
    expect(stub.calls.filter((c) => c.method === 'GET' && c.url.includes('kind=sync'))).toHaveLength(20)
  })

  it('立即同步 409 JOB_BUSY：确认后定位进行中 run 并跳详情', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sync-runs', respond: () => errorResponse(409, 'JOB_BUSY', '存在进行中的任务') },
      { method: 'GET', url: 'runs?limit=100', status: 200, body: { items: [runningRunBody('r-live')] } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm('ymall-test', true)
    const { wrapper, router } = await mountSyncList()
    await wrapper.find('[data-testid="sync-now"]').trigger('click')
    await flushPromises()
    expect(stub.calls.some((c) => c.method === 'GET' && c.url.includes('runs?limit=100'))).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/sync/r-live')
  })

  it('立即同步 409 JOB_BUSY：无可定位 run 时跳 /sync 列表', async () => {
    stub = stubFetch([
      { method: 'POST', url: '/sync-runs', respond: () => errorResponse(409, 'JOB_BUSY', '存在进行中的任务') },
      { method: 'GET', url: 'runs?limit=100', status: 200, body: { items: [] } },
      ...m2Routes(),
    ])
    stubInteractionsConfirm('ymall-test', true)
    const { wrapper, router } = await mountSyncList()
    await wrapper.find('[data-testid="sync-now"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/sync')
  })
})
