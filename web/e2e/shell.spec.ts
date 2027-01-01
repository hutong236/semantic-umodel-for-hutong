import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/**
 * BUG-5 视觉壳回归（仅新增用例）：① colorScheme:'dark' 仿真下 body 计算背景仍为浅色
 * （锁死深色模式黑底回归）；② 登录后全局壳可见——侧边栏含公共导航，页面级
 * 「退出」与 active-target 全局唯一。
 */

test('系统深色模式下页面背景保持浅色（无黑底）', async ({ page }) => {
  installMockApi(page)
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.goto('/sources/cmdb/discover')
  await expect(page.getByTestId('snapshot-head')).toBeVisible()
  const bodyBg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor)
  // var(--bg) = #f3f4f6 → rgb(243, 244, 246)
  expect(bodyBg).toBe('rgb(243, 244, 246)')
})

test('登录后渲染全局壳：侧边栏公共导航唯一，退出与活动目标唯一', async ({ page }) => {
  installMockApi(page)
  await page.goto('/settings/workspace')
  const sidebar = page.getByTestId('app-sidebar')
  await expect(sidebar).toBeVisible()
  await expect(sidebar.getByTestId('nav-sync')).toBeVisible()
  await expect(sidebar.getByTestId('nav-settings')).toBeVisible()
  await expect(page.getByTestId('nav-sync')).toHaveCount(1)
  await expect(page.getByTestId('active-target')).toHaveCount(1)
  await expect(page.getByRole('button', { name: '退出' })).toHaveCount(1)
})
