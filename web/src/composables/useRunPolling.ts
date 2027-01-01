import { onScopeDispose, ref } from 'vue'

/**
 * 运行轮询 composable（03-api.md 第 1 节）：2 秒起步，连续网络失败退避至 10 秒，
 * 终态或离页（onScopeDispose）停止。调用方在 fetcher 内自行判断终态后调用 stop。
 */
export interface RunPollingOptions {
  /** 起步间隔毫秒，默认 2000。 */
  startIntervalMs?: number
  /** 退避上限毫秒，默认 10000。 */
  maxIntervalMs?: number
  /** 每次失败的递增步长毫秒，默认 2000。 */
  stepMs?: number
}

export function useRunPolling(fetcher: () => Promise<void>, options: RunPollingOptions = {}) {
  const startIntervalMs = options.startIntervalMs ?? 2000
  const maxIntervalMs = options.maxIntervalMs ?? 10000
  const stepMs = options.stepMs ?? 2000

  const polling = ref(false)
  const failures = ref(0)
  /** 当前生效间隔（测试断言退避曲线用）。 */
  const intervalMs = ref(startIntervalMs)

  let timer: ReturnType<typeof setTimeout> | null = null
  let disposed = false

  async function tick(): Promise<void> {
    if (disposed || !polling.value) return
    try {
      await fetcher()
      // 成功：退避复位。
      failures.value = 0
      intervalMs.value = startIntervalMs
    } catch {
      failures.value += 1
      intervalMs.value = Math.min(startIntervalMs + failures.value * stepMs, maxIntervalMs)
    }
    if (polling.value && !disposed) {
      timer = setTimeout(tick, intervalMs.value)
    }
  }

  function start(): void {
    if (polling.value || disposed) return
    polling.value = true
    void tick()
  }

  function stop(): void {
    polling.value = false
    if (timer !== null) {
      clearTimeout(timer)
      timer = null
    }
  }

  // 离页停止：组件卸载或作用域销毁即清理定时器，不再发出 GET R。
  // onScopeDispose 同时覆盖组件 effectScope 与测试中的独立 effectScope。
  onScopeDispose(stop)

  return { polling, intervalMs, failures, start, stop }
}
