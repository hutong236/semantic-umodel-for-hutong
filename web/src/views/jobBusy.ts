import type { Router } from 'vue-router'
import { ApiError, client } from '@/api/client'
import type { RunDTO } from '@/api/types'
import { getSourceInteractions } from './source-interactions'

/**
 * 409 JOB_BUSY「打开当前任务」（主规格 cmdb-ui-pages：界面错误呈现）。
 * 提交类动作撞上一轮进行中的任务时：弹确认框提供「查看当前任务」按钮，
 * 定位进行中的 run 跳 /sync/:run_id；无可定位 run 时跳 /sync 列表
 * （结论列已区分「进行中」）。describeError 文案保持不变。
 */

/** 是否为 409 JOB_BUSY（存在进行中的任务）。 */
export function isJobBusy(err: unknown): boolean {
  return err instanceof ApiError && err.status === 409 && err.code === 'JOB_BUSY'
}

/** GET P/runs 不支持 status 过滤（零后端变更口径）：取最近 100 条按状态在客户端定位。 */
async function findRunningRun(targetId: string): Promise<RunDTO | null> {
  try {
    const data = await client.get<{ items: RunDTO[] }>(`/targets/${targetId}/runs`, { limit: 100 })
    return data.items.find((r) => r.status === 'queued' || r.status === 'running') ?? null
  } catch {
    return null
  }
}

/** 弹「查看当前任务」确认框，确认后定位并跳转；取消则停留本页。 */
export async function openCurrentTask(router: Router, targetId: string): Promise<void> {
  const confirmed = await getSourceInteractions().confirmOpenCurrentTask()
  if (!confirmed) return
  const run = await findRunningRun(targetId)
  await router.push(run ? `/sync/${run.id}` : '/sync')
}
