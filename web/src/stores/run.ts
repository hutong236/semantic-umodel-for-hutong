import { defineStore } from 'pinia'
import type { RunDTO } from '@/api/types'

/** 运行列表与详情缓存（03-api.md 第 1 节：同步列表按 kind=sync 初始化）。 */
export const useRunStore = defineStore('run', {
  state: () => ({
    syncRuns: [] as RunDTO[],
    syncLoaded: false,
    detailById: {} as Record<string, RunDTO>,
  }),
  getters: {
    runById: (state) => (id: string) => state.detailById[id] ?? null,
  },
  actions: {
    setSyncRuns(runs: RunDTO[]): void {
      this.syncRuns = runs
      this.syncLoaded = true
    },
    /** 轮询回包统一入缓存，列表与详情共享一份数据。 */
    upsertRun(run: RunDTO): void {
      this.detailById[run.id] = run
      const idx = this.syncRuns.findIndex((r) => r.id === run.id)
      if (idx >= 0) this.syncRuns.splice(idx, 1, run)
    },
  },
})
