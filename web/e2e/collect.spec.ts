import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/** 用例 ③：采集配置页——勾选保存（If-Match）→ 去映射入口。 */
test('勾选设备保存携带 If-Match，成功后给出去映射入口并跳转', async ({ page }) => {
  const mock = installMockApi(page, { selectionSaved: [] })
  await page.goto('/sources/cmdb/collect')
  await expect(page.getByTestId('selected-panel')).toBeVisible()

  await page.getByTestId('select-54').click()
  await page.getByTestId('select-55').click()
  await expect(page.getByTestId('collect-head')).toContainText('已选 2 台')

  await page.getByTestId('selection-save').click()
  await expect(page.getByTestId('saved-banner')).toContainText('已保存，共 2 台')
  const puts = mock.requests.filter((r) => r.path.endsWith('/selection') && r.method === 'PUT')
  expect(puts).toHaveLength(1)
  expect(puts[0]?.ifMatch).toBe('"12"')

  await page.getByTestId('go-mapping').click()
  await expect(page).toHaveURL('/sources/cmdb/mapping')
})

test('空选择保存被阻止，不发出请求', async ({ page }) => {
  const mock = installMockApi(page, { selectionSaved: [] })
  await page.goto('/sources/cmdb/collect')
  await page.getByTestId('selection-save').click()
  expect(mock.requests.filter((r) => r.path.endsWith('/selection') && r.method === 'PUT')).toHaveLength(0)
})
