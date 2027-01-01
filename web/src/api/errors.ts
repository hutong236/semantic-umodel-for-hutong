import { ApiError } from './client'

/**
 * 错误信封 → 界面文案映射（03-api.md 第 5 节）。
 * 401 由 client 统一跳登录，这里只产出提示文案；403 不自动重发；
 * 500/503 保留 request_id；412/428 由调用方按 details 细分处理。
 */
export function describeError(err: unknown, fallback = '操作失败'): string {
  if (!(err instanceof ApiError)) {
    return `${fallback}：网络错误，请稍后重试`
  }
  const code = err.code
  switch (err.status) {
    case 400:
    case 422: {
      const path = typeof err.details?.path === 'string' ? err.details.path : ''
      return path ? `${err.message}（${code}，位置 ${path}）` : `${err.message}（${code}）`
    }
    case 401:
      return '登录已过期，请重新登录'
    case 403:
      return `没有权限执行此操作，已停止且不会自动重试：${err.message}（${code}）`
    case 404:
      return `${err.message}（${code}）`
    case 409:
      if (code === 'JOB_BUSY') return `已有任务在执行，请等待当前任务结束后再试：${err.message}`
      return `${err.message}（${code}）`
    case 410:
      return `${err.message}（${code}）：产物已超出保留期，请查看更新的运行`
    case 428:
      return `缺少修订条件（${code}）：${err.message}，请刷新后重试`
    case 412:
      return `保存冲突（${code}）：${err.message}`
    case 429: {
      // 按服务端返回的 details.retry_after_seconds 精确退避（handlers_session 登录限速给出该字段）。
      const wait = typeof err.details?.retry_after_seconds === 'number' ? err.details.retry_after_seconds : 0
      return wait > 0
        ? `请求过于频繁（${code}）：${err.message}，请等待 ${wait} 秒后重试`
        : `请求过于频繁（${code}）：${err.message}，请稍后重试`
    }
    case 500:
    case 503: {
      const req = err.requestId ? `，请求 ID ${err.requestId}` : ''
      return `${err.message}（${code}${req}）；请先查询任务状态，失败现场已保留`
    }
    default:
      return `${err.message}（${code}）`
  }
}

/** 412 细分文案：按 details.changed 区分模型变更与快照更新（Gate A 默认建议 2）。 */
export function describeMappingConflict(err: ApiError): string {
  const changed = typeof err.details?.changed === 'string' ? err.details.changed : ''
  if (changed === 'model') {
    return '模型已更新，请刷新页面后核对，草稿已保留（不会自动覆盖本地编辑）'
  }
  if (changed === 'snapshot') {
    return '原始数据已更新，请重新采集；草稿已保留'
  }
  return `保存冲突（${err.code}）：${err.message}，草稿已保留`
}
