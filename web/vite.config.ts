import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    // 开发时 API 代理到本地 Go 服务（生产同源）。
    // 目标可经 SYNC_DEV_API_TARGET 覆盖（M2b 携带项：本机 8080 被占用时指向其他端口）。
    proxy: {
      '/api': process.env.SYNC_DEV_API_TARGET ?? 'http://127.0.0.1:8080',
    },
  },
  test: {
    environment: 'jsdom',
    // 只收集单测目录：Playwright e2e（e2e/*.spec.ts）由 make web-e2e 单独跑。
    include: ['tests/**/*.spec.ts'],
  },
})
