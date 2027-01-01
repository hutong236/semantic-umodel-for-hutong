import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/** 用例 ⑦：401 会话过期 → 跳登录（携带回跳）→ 重登回到原页面。 */
test('API 401 后跳登录，重新登录回到原页面', async ({ page }) => {
  const mock = installMockApi(page)
  await page.goto('/sources/cmdb/discover')
  await expect(page.getByTestId('snapshot-head')).toBeVisible()

  // 令下一次导航请求返回 401（mock 已排除发现页尾部 records 预取）：点同步页刷新触发 GET runs。
  mock.state.expireNext = true
  await page.getByTestId('nav-sync').click()
  await expect(page).toHaveURL(/\/login\?redirect=/)

  await page.locator('input[name="login"]').fill('admin')
  await page.locator('input[name="password"]').fill('pw')
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page).toHaveURL(/\/sync/)
})
