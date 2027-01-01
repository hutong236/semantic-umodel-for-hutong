import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/** 用例 ⑥：运行详情渲染 + partial 横幅与 readback。 */
test('partial 运行显示成功范围与失败点，不显示全量成功', async ({ page }) => {
  installMockApi(page)
  await page.goto('/sync/r-partial')
  await expect(page.getByTestId('banner-partial')).toContainText('部分写入')
  await expect(page.getByTestId('banner-partial')).toContainText('10/13')
  await expect(page.getByTestId('banner-unknown')).toBeHidden()
  // 步骤页签已加载。
  await expect(page.getByTestId('steps-table')).toBeVisible()
  // 回读核对 unavailable。
  await expect(page.getByTestId('readback-unavailable')).toBeVisible()
})

test('成功运行显示 matched 回读核对', async ({ page }) => {
  installMockApi(page)
  await page.goto('/sync/r-9')
  await expect(page.getByTestId('readback-matched')).toContainText('一致')
  await expect(page.getByTestId('run-metrics')).toContainText('已确认批次 2')
})
