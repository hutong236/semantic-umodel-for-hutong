import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { effectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { useRunPolling } from '@/composables/useRunPolling'

/** 轮询启停（AC14）：2 秒起步、连续失败退避至 10 秒、离页（scope 销毁）停止。 */

function inScope<T>(setup: () => T): { result: T; stop: () => void } {
  const scope = effectScope()
  let result: T
  scope.run(() => {
    result = setup()
  })
  return { result: result!, stop: () => scope.stop() }
}

describe('useRunPolling', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('起步间隔 2 秒并按计划轮询', async () => {
    const fetcher = vi.fn(async () => undefined)
    const { result } = inScope(() => useRunPolling(fetcher))
    result.start()
    await flushPromises()
    expect(fetcher).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(2000)
    expect(fetcher).toHaveBeenCalledTimes(2)
    expect(result.intervalMs.value).toBe(2000)
    result.stop()
    await vi.advanceTimersByTimeAsync(10000)
    expect(fetcher).toHaveBeenCalledTimes(2) // 停止后不再轮询
  })

  it('连续失败退避至 10 秒上限', async () => {
    const fetcher = vi.fn(async () => {
      throw new Error('network down')
    })
    const { result } = inScope(() => useRunPolling(fetcher))
    result.start()
    await flushPromises() // 第 1 次失败 → 下一次 4s
    expect(result.intervalMs.value).toBe(4000)
    await vi.advanceTimersByTimeAsync(4000)
    await flushPromises() // 第 2 次失败 → 6s
    expect(result.intervalMs.value).toBe(6000)
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises() // 第 3 次 → 8s
    await vi.advanceTimersByTimeAsync(8000)
    await flushPromises() // 第 4 次 → 10s
    await vi.advanceTimersByTimeAsync(10000)
    await flushPromises() // 第 5 次 → 仍 10s（封顶）
    expect(result.intervalMs.value).toBe(10000)
    await vi.advanceTimersByTimeAsync(10000)
    await flushPromises()
    expect(result.intervalMs.value).toBe(10000)
    result.stop()
  })

  it('成功后退避复位', async () => {
    let shouldFail = true
    const fetcher = vi.fn(async () => {
      if (shouldFail) throw new Error('x')
    })
    const { result } = inScope(() => useRunPolling(fetcher))
    result.start()
    await flushPromises()
    expect(result.intervalMs.value).toBe(4000)
    shouldFail = false
    await vi.advanceTimersByTimeAsync(4000)
    await flushPromises()
    expect(result.intervalMs.value).toBe(2000)
    result.stop()
  })

  it('离页（作用域销毁）停止轮询，不再发出请求', async () => {
    const fetcher = vi.fn(async () => undefined)
    const { result, stop } = inScope(() => useRunPolling(fetcher))
    result.start()
    await flushPromises()
    expect(result.polling.value).toBe(true)
    stop() // 组件卸载 → onUnmounted(stop)
    await flushPromises()
    expect(result.polling.value).toBe(false)
    const after = fetcher.mock.calls.length
    await vi.advanceTimersByTimeAsync(20000)
    await flushPromises()
    expect(fetcher.mock.calls.length).toBe(after)
  })
})
