import { expect, test } from '@playwright/test'
import { installMockApi } from './mock-api'

/** 用例 ②：发现页——未配置连接 → 表单 → 测试连接 → 保存 → 采集 202 轮询 → 七页签。 */
test('未配置连接时主体为表单，保存后切换到数据视图并出现七份页签', async ({ page }) => {
  const mock = installMockApi(page, { connectionConfigured: false, selectionSaved: [] })
  await page.goto('/sources/cmdb/discover')
  await expect(page.getByTestId('connection-form')).toBeVisible()

  await page.getByTestId('conn-url').fill('http://cmdb.test')
  // 测试连接：只发 POST S/test，不落库。
  await page.getByTestId('conn-test').click()
  await expect(page.getByTestId('test-result')).toContainText('连接成功')
  expect(mock.requests.filter((r) => r.path.endsWith('/test'))).toHaveLength(1)
  expect(mock.requests.filter((r) => r.path.endsWith('/connection') && r.method === 'PUT')).toHaveLength(0)

  await page.getByTestId('conn-save').click()
  await expect(page.getByTestId('snapshot-head')).toBeVisible()
  expect(mock.requests.filter((r) => r.path.endsWith('/connection') && r.method === 'PUT')).toHaveLength(1)
  await expect(page.getByRole('tab', { name: '设备 7', exact: true })).toBeVisible()
  await expect(page.getByRole('tab', { name: '关系类型 4', exact: true })).toBeVisible()
})

test('立即采集提交 202 并轮询至终态，七份数据页签带条数', async ({ page }) => {
  const mock = installMockApi(page, { selectionSaved: [] })
  await page.goto('/sources/cmdb/discover')
  await expect(page.getByTestId('snapshot-head')).toBeVisible()

  await page.getByTestId('collect-now').click()
  await expect.poll(() => mock.requests.filter((r) => r.path.endsWith('/collections')).length, { timeout: 10_000 }).toBe(1)
  const collectPosts = mock.requests.filter((r) => r.path.endsWith('/collections'))
  expect(collectPosts[0]?.idempotencyKey).toBeTruthy()
  // 轮询 GET R 至终态（mock 第 1 次 running、第 2 次成功）。
  await expect.poll(() => mock.requests.filter((r) => r.path === '/targets/t1/runs/rc-1').length, { timeout: 10_000 }).toBeGreaterThanOrEqual(2)

  // 七份数据页签存在（页签名带条数）。
  for (const name of ['设备 7', '设备模型 5', '通用字段 2', '模型分类 3', '关系类型 4', '设备关系 8', '字段目录 1']) {
    await expect(page.getByRole('tab', { name, exact: true })).toBeVisible()
  }
  // 页头「上次采集用时」（最近成功采集 run 的 started_at→finished_at：26 秒）。
  await expect(page.getByTestId('snapshot-head')).toContainText('上次采集用时 26 秒')
})

test('409 JOB_BUSY 弹「查看当前任务」确认框并跳转进行中的运行详情', async ({ page }) => {
  const mock = installMockApi(page, { busyCollections: true })
  await page.goto('/sources/cmdb/discover')
  await expect(page.getByTestId('snapshot-head')).toBeVisible()

  await page.getByTestId('collect-now').click()
  const box = page.locator('.el-message-box')
  await expect(box).toBeVisible()
  await expect(box).toContainText('已有任务在执行')
  await box.getByRole('button', { name: '查看当前任务' }).click()

  // 定位到进行中的 run（mock 无 kind 过滤的 GET P/runs 返回 r-live）并跳详情。
  await expect(page).toHaveURL('/sync/r-live')
  expect(mock.requests.some((r) => r.path === '/targets/t1/runs' && r.query.includes('limit=100'))).toBe(true)
})
