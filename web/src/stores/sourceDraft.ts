import { defineStore } from 'pinia'
import { client, getWithETag } from '@/api/client'
import type {
  ConnectionDTO,
  CredentialStatusDTO,
  MappingDTO,
  ModelDTO,
  RunDTO,
  SelectionDTO,
  SnapshotDTO,
  TargetDTO,
} from '@/api/types'

/**
 * CMDB 来源共享状态缓存（架构 §2.2：Pinia 只缓存数据，轮询在组件级 composable）。
 * 草稿（勾选/映射）与已保存值分开存放，脏状态据此实时计算，供 StageNav 与各页共用。
 */

const SOURCE = 'cmdb'

export interface RelationStats {
  total: number
  bothIn: number
  otherOut: number
}

export const useSourceDraftStore = defineStore('sourceDraft', {
  state: () => ({
    source: SOURCE,
    // 活动目标。
    targetId: '',
    workspace: '',
    environment: '',
    targetRevision: 0,
    targetsLoaded: false,
    bootstrapError: '',

    // 发现：连接。
    connection: null as ConnectionDTO | null,
    connectionConfigured: false,
    connectionETag: '',
    credential: { configured: false } as CredentialStatusDTO,

    // 发现：快照（null = 未成功采集过）。
    snapshot: null as SnapshotDTO | null,
    snapshotError: '',
    // 最近一次采集任务（页头状态行与失败原因）。
    lastCollect: null as RunDTO | null,

    // 采集配置草稿。
    selectionIds: [] as number[],
    savedSelectionIds: [] as number[],
    selectionETag: '',
    selectionRevision: 0,
    selectionConflict: '',
    /** 412 后重读的服务端当前勾选（展示版本差异）。 */
    serverSelectionIds: [] as number[],
    // 相关关系统计（采集配置页计算后回填，StageNav 展示）。
    relationStats: null as RelationStats | null,

    // 映射配置草稿。
    mapping: null as MappingDTO | null,
    savedMapping: null as MappingDTO | null,
    mappingETag: '',
    mappingRevision: 0,
    mappingConflict: '',
    // 模型（GET P/model）：cached=true 时禁止保存映射。
    model: null as ModelDTO | null,

    // 最近一次试算（GET P/runs?kind=trial&limit=1）。
    latestTrial: null as RunDTO | null,

    // 进行中的 bootstrap promise（瞬态，不参与任何持久化/序列化）。
    bootstrapFlight: null as Promise<void> | null,
  }),

  getters: {
    hasSnapshot: (state) => state.snapshot !== null,
    /** 快照数据时间（页头固定一行；采集失败保留旧值）。 */
    observedAt: (state) => state.snapshot?.observed_at ?? '',
    snapshotCounts(): Record<string, number> {
      return this.snapshot?.meta?.counts ?? {}
    },

    selectionDirty: (state): boolean => sortedOf(state.selectionIds) !== sortedOf(state.savedSelectionIds),
    selectionReady(): boolean {
      return !this.selectionDirty && this.savedSelectionIds.length > 0
    },
    mappingDirty: (state): boolean => JSON.stringify(normalizeMapping(state.mapping)) !== JSON.stringify(normalizeMapping(state.savedMapping)),
    mappingReady(): boolean {
      return !this.mappingDirty && this.savedMapping !== null
    },
    /** 两份配置未保存的修改（StageNav 注明「按未保存的修改计算」）。 */
    hasUnsaved(): boolean {
      return this.selectionDirty || this.mappingDirty
    },
    /** 输入步前置条件：两份配置都已保存且未修改。 */
    configsSaved(): boolean {
      return this.savedSelectionIds.length > 0 && this.savedMapping !== null && !this.hasUnsaved
    },

    /** 输入步试算状态：可写入 / 已过期 / 错误（Gate A 默认建议 3：读最近一条试算的 eligible 与 stale_reasons）。 */
    trialState(): 'none' | 'ok' | 'stale' | 'error' {
      const t = this.latestTrial
      if (!t || t.status === 'queued' || t.status === 'running') return 'none'
      if (t.status !== 'succeeded') return 'error'
      const summary = t.summary ?? {}
      const reasons = summary.stale_reasons ?? []
      // 试算之后又采集了新快照：结果标为已过期（cmdb-ui.md 5）。
      const snapshotStale = (t.sources?.[0]?.snapshot_id ?? '') !== (this.snapshot?.id ?? '')
      if (summary.eligible !== true || reasons.length > 0 || snapshotStale || !this.configsSaved) return 'stale'
      return 'ok'
    },
  },

  actions: {
    /**
     * 布局挂载时拉取共享上下文：活动目标、连接、快照、两份配置、模型、最近试算。
     * 首屏 AppShell / SourceLayout / 页面视图会同时挂载并各自调用本方法，
     * `targetsLoaded` 只在完成后置位，拦不住并发——用进行中 promise 复用（single-flight），
     * 并发调用共享同一趟请求，避免 1 /targets + 8 子 GET 的成倍重复。
     */
    async bootstrap(force = false): Promise<void> {
      if (!force) {
        if (this.targetsLoaded) return
        if (this.bootstrapFlight) return this.bootstrapFlight
      }
      const flight: Promise<void> = (async () => {
        this.bootstrapError = ''
        try {
          const { data } = await getWithETag<{ items: TargetDTO[] }>('/targets', { limit: 100 })
          const active = data.items.find((t) => t.active)
          if (!active) {
            this.targetsLoaded = true
            this.bootstrapError = '没有活动目标，请先在设置页登记并激活目标'
            return
          }
          this.targetId = active.id
          this.workspace = active.workspace
          this.environment = active.environment
          this.targetRevision = active.revision
          this.targetsLoaded = true
          const settled = await Promise.allSettled([
            this.loadConnection(),
            this.loadCredential(),
            this.loadSnapshot(),
            this.loadSelection(),
            this.loadMapping(),
            this.loadModel(),
            this.loadLatestTrial(),
            this.loadLastCollect(),
          ])
          // 子加载失败不再吞错：聚合原因写入 bootstrapError（SourceLayout 全局警示，用户可见）。
          const failures = settled
            .filter((r): r is PromiseRejectedResult => r.status === 'rejected')
            .map((r) => (r.reason instanceof Error ? r.reason.message : String(r.reason)))
          if (failures.length > 0) {
            this.bootstrapError = `部分共享状态加载失败（${failures.length} 项）：${failures.join('；')}，请刷新页面重试`
          }
        } catch (err) {
          this.bootstrapError = err instanceof Error ? err.message : '加载共享状态失败'
        }
      })()
      this.bootstrapFlight = flight
      try {
        await flight
      } finally {
        if (this.bootstrapFlight === flight) this.bootstrapFlight = null
      }
    },

    async loadConnection(): Promise<void> {
      try {
        const { data, etag } = await getWithETag<ConnectionDTO>(`/targets/${this.targetId}/sources/${SOURCE}/connection`)
        this.connection = data
        this.connectionETag = etag ?? `"${this.targetRevision}"`
        this.connectionConfigured = true
      } catch {
        this.connection = null
        this.connectionETag = ''
        this.connectionConfigured = false
        // 未配置 404 的错误响应 ETag 进不了 getWithETag 的返回路径（client.ts 对 !ok 直接抛错），
        // 回退 If-Match 的 targetRevision 又只在 bootstrap 刷新——settings/schedule 保存推进
        // 共享修订后即陈旧，保存与 412 重试都会用旧值必 412（BUG-9）。
        // 失败路径顺带重读目标修订，保证成功（ETag 响应头）/失败（targetRevision）都有现行修订来源。
        await this.refreshTargetRevision()
      }
    },

    /** 重读活动目标修订：连接未配置时保存 If-Match 的回退来源（DiscoverView `connectionETag || targetRevision`）。 */
    async refreshTargetRevision(): Promise<void> {
      try {
        const { data } = await getWithETag<{ items: TargetDTO[] }>('/targets', { limit: 100 })
        const active = data.items.find((t) => t.active)
        if (active && active.id === this.targetId) this.targetRevision = active.revision
      } catch {
        // 重读失败保留旧值：保存 412 后重读连接会再次进入本路径。
      }
    },

    async loadCredential(): Promise<void> {
      try {
        this.credential = await client.get<CredentialStatusDTO>(`/targets/${this.targetId}/credentials/${SOURCE}`)
      } catch {
        this.credential = { configured: false }
      }
    },

    async loadSnapshot(): Promise<void> {
      this.snapshotError = ''
      try {
        this.snapshot = await client.get<SnapshotDTO>(`/targets/${this.targetId}/sources/${SOURCE}/snapshot`)
      } catch (err) {
        this.snapshot = null
        this.snapshotError = err instanceof Error ? err.message : '来源尚未采集'
      }
    },

    async loadSelection(): Promise<void> {
      const { data, etag } = await getWithETag<SelectionDTO>(`/targets/${this.targetId}/sources/${SOURCE}/selection`)
      const ids = data.include_device_ids ?? []
      this.selectionETag = etag ?? `"${ids.length}"`
      this.selectionIds = [...ids]
      this.savedSelectionIds = [...ids]
    },

    async loadMapping(): Promise<void> {
      const { data, etag } = await getWithETag<MappingDTO>(`/targets/${this.targetId}/sources/${SOURCE}/mapping`)
      this.mappingETag = etag ?? ''
      this.mapping = data
      this.savedMapping = JSON.parse(JSON.stringify(data)) as MappingDTO
    },

    async loadModel(): Promise<void> {
      try {
        this.model = await client.get<ModelDTO>(`/targets/${this.targetId}/model`)
      } catch {
        this.model = null
      }
    },

    async loadLatestTrial(): Promise<void> {
      try {
        const data = await client.get<{ items: RunDTO[] }>(`/targets/${this.targetId}/runs`, { kind: 'trial', limit: 1 })
        this.latestTrial = data.items[0] ?? null
      } catch {
        this.latestTrial = null
      }
    },

    /** 最近一次采集 run（发现页页头「上次采集用时」：最近一条 collection run，succeeded 才显示用时）。 */
    async loadLastCollect(): Promise<void> {
      try {
        const data = await client.get<{ items: RunDTO[] }>(`/targets/${this.targetId}/runs`, { kind: 'collection', limit: 1 })
        this.lastCollect = data.items[0] ?? null
      } catch {
        this.lastCollect = null
      }
    },

    markSelectionSaved(revision: number, ids: number[]): void {
      this.selectionETag = `"${revision}"`
      this.selectionRevision = revision
      this.selectionIds = [...ids]
      this.savedSelectionIds = [...ids]
      this.selectionConflict = ''
    },

    markMappingSaved(revision: number, mapping: MappingDTO): void {
      this.mappingETag = `"${revision}"`
      this.mappingRevision = revision
      this.mapping = JSON.parse(JSON.stringify(mapping)) as MappingDTO
      this.savedMapping = JSON.parse(JSON.stringify(mapping)) as MappingDTO
      this.mappingConflict = ''
    },
  },
})

function sortedOf(ids: number[]): string {
  return [...ids].sort((a, b) => a - b).join(',')
}

/** 归一映射用于脏比较：实体条目按 record 排序，忽略键顺序。 */
function normalizeMapping(m: MappingDTO | null): unknown {
  if (!m) return null
  return {
    entities: [...(m.entities ?? [])].map((e) => ({ record: e.record, entityType: e.entityType })).sort((a, b) => a.record.localeCompare(b.record)),
    keys: m.keys ?? {},
    fields: m.fields ?? {},
    relations: [...(m.relations ?? [])].map((r) => ({ from: r.from, type: r.type, attrs: r.attrs ?? {} })).sort((a, b) => a.from.localeCompare(b.from)),
  }
}
