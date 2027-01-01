import { ElMessage, ElMessageBox } from 'element-plus'

/**
 * 来源五页的交互副作用集中在可注入模块（与 settings-interactions.ts 同模式）：
 * 页面逻辑保持纯函数便于 vitest；测试通过 setSourceInteractions 覆盖。
 */
export interface SourceInteractions {
  notifySuccess: (message: string) => void
  notifyError: (message: string) => void
  notifyWarning: (message: string) => void
  /** 确认写入弹窗：输入目标工作空间名精确匹配；返回 null 表示取消。 */
  confirmWrite: (args: { workspace: string; trialEntities: number; trialRelations: number }) => Promise<string | null>
  /** 警告放行确认（映射保存有警告时弹窗确认）；返回 true 表示继续保存。 */
  confirmProceed: (message: string) => Promise<boolean>
  /** 409 JOB_BUSY 打开当前任务确认框（主规格「409 JOB_BUSY 打开当前任务」）；返回 true 表示查看。 */
  confirmOpenCurrentTask: () => Promise<boolean>
}

const defaultInteractions: SourceInteractions = {
  notifySuccess: (message) => ElMessage.success(message),
  notifyError: (message) => ElMessage.error(message),
  notifyWarning: (message) => ElMessage.warning(message),
  confirmWrite: async ({ workspace, trialEntities, trialRelations }) => {
    try {
      // cmdb-ui.md 5.5 三件事：整轮同步重新采集全部启用来源；本页试算数只是本子系统部分；
      // 一轮进行中时不能再触发（前端无法感知全局，运行冲突由服务端 409 JOB_BUSY 兜底）。
      const result = await ElMessageBox.prompt(
        [
          `这一步运行一轮完整同步：重新采集全部启用的子系统，全部成功后转换、合成，按计划分批写入目标工作空间；`,
          `任何一个启用的子系统采集失败，这一轮就不写入。`,
          `本页试算为 ${trialEntities} 个实体、${trialRelations} 条关系，只是 CMDB 子系统这一部分，不是整轮写入的数量；`,
          `整轮写入的是全部子系统合成后的数据，数量在同步详情里，以实际写入为准。`,
          `一轮同步进行中时，「同步并写入」和「同步」页的「立即同步」都不能再点。`,
          `请输入目标工作空间名「${workspace}」确认：`,
        ].join('\n'),
        '同步并写入',
        { confirmButtonText: '确认写入', cancelButtonText: '取消', inputValue: '' },
      )
      return result.value ?? ''
    } catch {
      return null
    }
  },
  confirmProceed: async (message) => {
    try {
      await ElMessageBox.confirm(message, '存在警告', {
        confirmButtonText: '仍然保存',
        cancelButtonText: '返回修改',
        type: 'warning',
      })
      return true
    } catch {
      return false
    }
  },
  confirmOpenCurrentTask: async () => {
    try {
      await ElMessageBox.confirm(
        '已有任务在执行，本操作已停止且未消耗幂等键。可以打开当前任务查看进度，等它结束后再试。',
        '已有任务在执行',
        { confirmButtonText: '查看当前任务', cancelButtonText: '关闭', type: 'warning' },
      )
      return true
    } catch {
      return false
    }
  },
}

let current: SourceInteractions = defaultInteractions

export function getSourceInteractions(): SourceInteractions {
  return current
}

export function setSourceInteractions(next: Partial<SourceInteractions>): void {
  current = { ...defaultInteractions, ...next }
}

export function resetSourceInteractions(): void {
  current = defaultInteractions
}
