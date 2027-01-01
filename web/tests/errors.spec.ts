import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { describeError, describeMappingConflict } from '@/api/errors'

/** 错误信封 → 文案映射（03-api.md 第 5 节 / AC16）。 */

function apiErr(status: number, code: string, message: string, details?: Record<string, unknown>): ApiError {
  return new ApiError(status, code, message, 'req-9', details)
}

describe('describeError', () => {
  it('401 提示重新登录', () => {
    expect(describeError(apiErr(401, 'LOGIN_REQUIRED', '未登录'))).toContain('重新登录')
  })

  it('403 提示权限且不自动重发', () => {
    const text = describeError(apiErr(403, 'FORBIDDEN', '需要管理员'))
    expect(text).toContain('没有权限')
    expect(text).toContain('不会自动重试')
  })

  it('409 JOB_BUSY 提示已有任务在执行', () => {
    expect(describeError(apiErr(409, 'JOB_BUSY', '已有任务'))).toContain('已有任务在执行')
  })

  it('409 TRIAL_STALE 透传服务端信息', () => {
    expect(describeError(apiErr(409, 'TRIAL_STALE', '原始数据已更新'))).toContain('原始数据已更新')
  })

  it('429 提示稍后重试', () => {
    expect(describeError(apiErr(429, 'RATE_LIMITED', '太快了'))).toContain('稍后重试')
  })

  it('429 携带 retry_after_seconds 时按服务端等待时间提示退避', () => {
    const text = describeError(apiErr(429, 'RATE_LIMITED', '登录尝试过于频繁', { retry_after_seconds: 64 }))
    expect(text).toContain('请等待 64 秒后重试')
    expect(text).not.toContain('请稍后重试')
    // 非数值字段回退到通用文案。
    expect(describeError(apiErr(429, 'RATE_LIMITED', '太快了', { retry_after_seconds: 'soon' }))).toContain('请稍后重试')
  })

  it('500/503 展示 request_id', () => {
    const text = describeError(apiErr(503, 'MODEL_UNAVAILABLE', '模型不可读'))
    expect(text).toContain('req-9')
    expect(text).toContain('MODEL_UNAVAILABLE')
  })

  it('410 提示产物已过保留期', () => {
    expect(describeError(apiErr(410, 'OUTPUT_EXPIRED', '产物已清理'))).toContain('保留期')
  })

  it('412/428 给出冲突与缺条件文案', () => {
    expect(describeError(apiErr(412, 'REVISION_MISMATCH', '修订变化'))).toContain('保存冲突')
    expect(describeError(apiErr(428, 'REVISION_REQUIRED', '缺少 If-Match'))).toContain('缺少修订条件')
  })

  it('非 ApiError 给网络错误兜底', () => {
    expect(describeError(new TypeError('fetch failed'), '保存失败')).toContain('网络错误')
  })
})

describe('describeMappingConflict（Gate A 默认建议 2）', () => {
  it('模型变更 → 模型已更新、草稿保留、不自动覆盖', () => {
    expect(describeMappingConflict(apiErr(412, 'REVISION_MISMATCH', '模型已变化', { changed: 'model' }))).toContain('模型已更新')
    expect(describeMappingConflict(apiErr(412, 'REVISION_MISMATCH', 'x', { changed: 'model' }))).toContain('草稿已保留')
  })

  it('快照更新 → 原始数据已更新、请重新采集', () => {
    expect(describeMappingConflict(apiErr(412, 'REVISION_MISMATCH', 'x', { changed: 'snapshot' }))).toContain('原始数据已更新，请重新采集')
  })

  it('未知 changed → 通用冲突文案', () => {
    expect(describeMappingConflict(apiErr(412, 'REVISION_MISMATCH', '修订变化'))).toContain('草稿已保留')
  })
})
