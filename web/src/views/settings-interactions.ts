import { ElMessage, ElMessageBox } from 'element-plus'

/**
 * 交互副作用集中在可注入模块，页面逻辑保持纯函数便于路由级测试。
 * 测试通过 setInteractions 覆盖，生产代码不感知测试。
 */
export interface SettingsInteractions {
  /** 切换目标前的名称确认弹窗；返回 null 表示取消。 */
  confirmSwitch: (workspace: string) => Promise<string | null>
  notifySuccess: (message: string) => void
  notifyError: (message: string) => void
}

const defaultInteractions: SettingsInteractions = {
  confirmSwitch: async (workspace: string) => {
    try {
      const result = await ElMessageBox.prompt(
        `切换到目标「${workspace}」会停用其调度并推进修订。请输入工作空间名称确认：`,
        '切换活动目标',
        { confirmButtonText: '切换', cancelButtonText: '取消', inputValue: '' },
      )
      return result.value
    } catch {
      return null
    }
  },
  notifySuccess: (message: string) => ElMessage.success(message),
  notifyError: (message: string) => ElMessage.error(message),
}

let current: SettingsInteractions = defaultInteractions

export function getInteractions(): SettingsInteractions {
  return current
}

export function setInteractions(next: Partial<SettingsInteractions>): void {
  current = { ...defaultInteractions, ...next }
}

export function resetInteractions(): void {
  current = defaultInteractions
}
