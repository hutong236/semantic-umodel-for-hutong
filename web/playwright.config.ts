import { defineConfig } from '@playwright/test'

/**
 * Playwright e2e（M2b）：本地 Chromium，page.route mock /api/v1/*，
 * 不依赖真实 Go 服务与 CMDB 上游（真实端到端联调由 AC13 承担）。不进 CI。
 */
export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  use: {
    baseURL: 'http://127.0.0.1:4173',
    headless: true,
  },
  webServer: {
    // --host 127.0.0.1：vite 7 默认绑 localhost（可能落 IPv6），baseURL 用 IPv4 保证可达。
    command: 'npm run dev -- --host 127.0.0.1 --port 4173 --strictPort',
    url: 'http://127.0.0.1:4173',
    reuseExistingServer: true,
    timeout: 90_000,
  },
  projects: [{ name: 'chromium', use: { browserName: 'chromium' } }],
})
