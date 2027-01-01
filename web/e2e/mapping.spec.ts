import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/** 用例 ④：映射配置页——保存请求头断言（三条件）与 412 提示。 */

/** 等设备记录加载完成（save 的校验依赖已加载设备），再点保存并放行警告弹窗。 */
async function saveWithWarningConfirm(page: import('@playwright/test').Page): Promise<void> {
  await expect(page.getByTestId('entity-summary')).toContainText('7 台设备')
  await page.getByTestId('mapping-save').click()
  // 夹具映射存在未配候选路径的可选字段（display_name）→ 警告弹窗确认后放行。
  const dialog = page.locator('.el-message-box')
  try {
    await dialog.getByRole('button', { name: '仍然保存' }).click({ timeout: 3000, force: true })
  } catch {
    // 无警告时直接保存。
  }
}

test('保存 PUT S/mapping 请求头同时包含 If-Match、If-Model-Match、If-Snapshot-Match', async ({ page }) => {
  const mock = installMockApi(page)
  await page.goto('/sources/cmdb/mapping')
  await expect(page.getByTestId('mapping-head')).toBeVisible()

  await saveWithWarningConfirm(page)
  await expect(page.getByTestId('mapping-saved')).toContainText('已保存（修订 14）')
  const puts = mock.requests.filter((r) => r.path.endsWith('/mapping') && r.method === 'PUT')
  expect(puts).toHaveLength(1)
  expect(puts[0]?.ifMatch).toBe('"12"')
  expect(puts[0]?.ifModelMatch).toBe('fp-full-1')
  expect(puts[0]?.ifSnapshotMatch).toBe('snap-1')
})

test('保存返回 412（模型变更）时展示冲突文案且草稿保留', async ({ page }) => {
  const mock = installMockApi(page, { failFirstMappingPUT: true })
  await page.goto('/sources/cmdb/mapping')
  await saveWithWarningConfirm(page)
  await expect(page.getByTestId('mapping-conflict')).toContainText('模型已更新')
  await expect(page.getByTestId('mapping-conflict')).toContainText('草稿已保留')
  expect(mock.state.mappingPUTs).toBe(1)
})
