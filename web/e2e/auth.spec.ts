import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/** 用例 ①：登录、路由守卫回跳、登出。 */
test('未登录访问受保护页跳登录，登录后回到原页面', async ({ page }) => {
  installMockApi(page, { sessionValid: false })
  await page.goto('/sources/cmdb/discover')
  await expect(page).toHaveURL(/\/login\?redirect=/)

  // 登录成功后回跳原页面。
  await page.locator('input[name="login"]').fill('admin')
  await page.locator('input[name="password"]').fill('pw')
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page).toHaveURL('/sources/cmdb/discover')
})

test('登录成功跳设置页；登出回到登录页', async ({ page }) => {
  installMockApi(page)
  await page.goto('/login')
  await expect(page).toHaveURL('/login')
  await page.locator('input[name="login"]').fill('admin')
  await page.locator('input[name="password"]').fill('pw')
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page).toHaveURL('/settings/workspace')

  await page.getByRole('button', { name: '退出' }).click()
  await expect(page).toHaveURL('/login')
})
