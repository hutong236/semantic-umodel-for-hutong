import { expect, test, type Page } from '@playwright/test'
import { installMockApi, type MockApi } from './mock-api'

/** 用例 ⑤：输入页——试算 202 轮询、结论条、确认弹窗（名称匹配）与 202 跳转。 */
async function runTrial(page: Page, mock: MockApi): Promise<void> {
  await page.getByTestId('trial-run').click()
  await expect.poll(() => mock.state.trialCalls, { timeout: 10_000 }).toBe(1)
  // 轮询 GET R 至终态（mock 第 1 次 running、第 2 次成功）。
  await expect.poll(
    () => mock.requests.filter((r) => r.path === '/targets/t1/runs/tr-new').length,
    { timeout: 15_000 },
  ).toBeGreaterThanOrEqual(2)
  await expect(page.getByTestId('conclusion-bar')).toContainText('可以写入')
}

test('试算 202 轮询后结论条渲染，写入内容页签标注未写入 uModel', async ({ page }) => {
  const mock = installMockApi(page)
  await page.goto('/sources/cmdb/input')
  await runTrial(page, mock)
  // 写入内容页签：只读 JSON，标注「试算结果，未写入 uModel」。
  await page.getByRole('tab', { name: '写入内容' }).click()
  await expect(page.getByTestId('payload-json')).toContainText('试算结果，未写入 uModel')
})

test('确认弹窗：名称不匹配前端拦截不发请求；匹配后携带 Idempotency-Key 提交并跳转', async ({ page }) => {
  const mock = installMockApi(page)
  await page.goto('/sources/cmdb/input')
  await runTrial(page, mock)

  await page.getByTestId('write-now').click()
  const box = page.locator('.el-message-box')
  await expect(box).toBeVisible()
  // 等弹窗入场动画结束，避免按钮处于不稳定态。
  await page.waitForTimeout(600)
  // 文案包含 cmdb-ui.md 5.5 三件事。
  await expect(box).toContainText('重新采集全部启用的子系统')
  await expect(box).toContainText('只是 CMDB 子系统这一部分')
  await expect(box).toContainText('都不能再点')

  // 名称不匹配：拦截，不发 POST P/sync-runs；确认后弹窗关闭。
  await box.locator('input').fill('wrong-workspace')
  await box.getByRole('button', { name: '确认写入' }).click({ force: true })
  await expect(box).toBeHidden()
  expect(mock.state.syncRunPosts).toBe(0)

  // 第二次打开：精确匹配 → 提交并跳转同步详情。
  await page.getByTestId('write-now').click()
  await expect(box).toBeVisible()
  await page.waitForTimeout(600)
  await box.locator('input').fill('ymall-test')
  await box.getByRole('button', { name: '确认写入' }).click({ force: true })
  await expect(page).toHaveURL('/sync/r-9')
  expect(mock.state.syncRunPosts).toBe(1)
  const posts = mock.requests.filter((r) => r.path.endsWith('/sync-runs'))
  expect(posts[0]?.idempotencyKey).toBeTruthy()
})
