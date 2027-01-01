<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { client } from '@/api/client'
import { describeError } from '@/api/errors'
import type { BatchDTO, DiffDTO, IssueDTO, LineageDTO, RecordsPageDTO, RunDTO, StepDTO } from '@/api/types'
import { useRunStore } from '@/stores/run'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { useRunPolling } from '@/composables/useRunPolling'
import { getSourceInteractions } from './source-interactions'

/**
 * 同步详情（架构 §7 /sync/:runId）：steps/batches/issues/results/diff/lineage/neighbors
 * 入口与 summary.readback 核对；轮询 2 秒起步、连续失败退避至 10 秒、终态或离页停止；
 * partial 显示成功范围与失败点，unknown 优先显示结果未知，均不显示全量成功。
 */
const route = useRoute()
const runs = useRunStore()
const draft = useSourceDraftStore()
const notify = () => getSourceInteractions()

/** GET R/results 读取上限页数（10 页 × 100 条，触顶显示警示不静默截断）。 */
const MAX_RESULT_PAGES = 10

const run = ref<RunDTO | null>(null)
const loadError = ref('')
const activeTab = ref('steps')

const runId = computed(() => String(route.params.runId ?? ''))
const targetId = computed(() => run.value?.target_id ?? draft.targetId)

function isFinal(value: RunDTO | null): boolean {
  return value !== null && value.status !== 'queued' && value.status !== 'running'
}

const { polling, start: startPolling, stop: stopPolling } = useRunPolling(pollRun)

async function pollRun(): Promise<void> {
  try {
    const fresh = await client.get<RunDTO>(`/targets/${targetId.value}/runs/${runId.value}`)
    run.value = fresh
    runs.upsertRun(fresh)
    loadError.value = ''
    if (isFinal(fresh)) stopPolling()
  } catch (err) {
    loadError.value = describeError(err, '查询运行状态失败')
    throw err
  }
}

async function loadRun(): Promise<void> {
  try {
    await draft.bootstrap()
    const fresh = await client.get<RunDTO>(`/targets/${targetId.value}/runs/${runId.value}`)
    run.value = fresh
    runs.upsertRun(fresh)
    if (!isFinal(fresh)) startPolling()
    loadError.value = ''
    // 默认页签懒加载兜底：首次进入即加载当前激活页签。
    void loadTab(activeTab.value)
  } catch (err) {
    loadError.value = describeError(err, '读取运行详情失败')
  }
}

watch(runId, () => {
  run.value = null
  void loadRun()
})

// ---------- 汇总与横幅 ----------
const summary = computed(() => run.value?.summary ?? {})
const entityTotal = computed(() => Object.values(summary.value.entity_counts ?? {}).reduce((a: number, b) => a + Number(b), 0))
const relationTotal = computed(() => Object.values(summary.value.relation_counts ?? {}).reduce((a: number, b) => a + Number(b), 0))

const readback = computed(() => summary.value.readback)

const banner = computed(() => {
  const value = run.value
  if (!value) return null
  // unknown 优先于 partial：结果未知提示，两者都不显示全量成功。
  if (value.write_state === 'unknown' || value.status === 'unknown') {
    return {
      tone: 'error' as const,
      testid: 'banner-unknown',
      text: `结果未知：发送后未取得确定回执或运行被中断，无法排除部分生效（已确认 ${summary.value.confirmed_batches ?? 0} 批）。请核对远端与批次后处置，本页不显示全量成功。`,
    }
  }
  if (value.write_state === 'partial' || value.status === 'partial') {
    return {
      tone: 'warning' as const,
      testid: 'banner-partial',
      text: `部分写入：已确认 ${summary.value.confirmed_batches ?? 0}/${summary.value.planned_batches ?? 0} 批（${summary.value.confirmed_records ?? 0} 条），第 ${summary.value.failed_seq ?? '—'} 批失败（${value.error_code ?? 'BATCH_REJECTED'}）。成功范围如上，失败点见批次页签。`,
    }
  }
  return null
})

const failedBanner = computed(() => {
  const value = run.value
  if (!value || value.status !== 'failed') return null
  // 失败横幅只陈述 run 本身；轮询/加载错误单独呈现（不拼接混淆）。
  return { tone: 'error' as const, testid: 'banner-failed', text: `运行失败（${value.error_code ?? 'FAILED'}）：详见步骤与来源` }
})

// ---------- 子资源（页签懒加载） ----------
const steps = ref<StepDTO[]>([])
const batches = ref<BatchDTO[]>([])
const issues = ref<IssueDTO[]>([])
const subLoading = ref(false)
const subError = ref('')

async function loadTab(name: string): Promise<void> {
  if (!run.value) return
  if (name === 'steps' && steps.value.length > 0) return
  if (name === 'batches' && batches.value.length > 0) return
  if (name === 'issues' && issues.value.length > 0) return
  subLoading.value = true
  subError.value = ''
  try {
    if (name === 'steps') {
      const data = await client.get<{ items: StepDTO[] }>(`/targets/${targetId.value}/runs/${runId.value}/steps`, { limit: 100 })
      steps.value = data.items
    } else if (name === 'batches') {
      const data = await client.get<{ items: BatchDTO[] }>(`/targets/${targetId.value}/runs/${runId.value}/batches`, { limit: 100 })
      batches.value = data.items
    } else if (name === 'issues') {
      const data = await client.get<{ items: IssueDTO[] }>(`/targets/${targetId.value}/runs/${runId.value}/issues`, { limit: 100 })
      issues.value = data.items
    }
  } catch (err) {
    subError.value = describeError(err, '读取运行报告失败')
  } finally {
    subLoading.value = false
  }
}

function onTabChange(name: string | number): void {
  const tab = String(name)
  if (['steps', 'batches', 'issues'].includes(tab)) void loadTab(tab)
  else if (tab === 'diff' && !diff.value) void loadDiff('baseline')
}

// ---------- 计划集检索 ----------
const resultPart = ref<'entities' | 'relations' | 'elements'>('entities')
const resultQuery = ref('')
const results = ref<Record<string, unknown>[]>([])
const resultPlanned = ref(false)
const resultsTruncated = ref(false)

async function loadResults(): Promise<void> {
  if (!run.value) return
  subLoading.value = true
  subError.value = ''
  try {
    const items: Record<string, unknown>[] = []
    let cursor = '0'
    let truncated = false
    for (let page = 0; page < MAX_RESULT_PAGES; page++) {
      const result = await client.get<RecordsPageDTO>(`/targets/${targetId.value}/runs/${runId.value}/results`, {
        part: resultPart.value,
        q: resultQuery.value || undefined,
        limit: 100,
        cursor,
      })
      items.push(...result.items)
      resultPlanned.value = true
      if (!result.next_cursor) {
        truncated = false
        break
      }
      cursor = result.next_cursor
      truncated = true
    }
    resultsTruncated.value = truncated
    results.value = items
  } catch (err) {
    subError.value = describeError(err, '读取计划集失败')
  } finally {
    subLoading.value = false
  }
}

// ---------- 差异 ----------
const diff = ref<DiffDTO | null>(null)
const diffAgainst = ref<'trial' | 'baseline'>('baseline')

async function loadDiff(against: 'trial' | 'baseline'): Promise<void> {
  if (!run.value) return
  diffAgainst.value = against
  subLoading.value = true
  try {
    diff.value = await client.get<DiffDTO>(`/targets/${targetId.value}/runs/${runId.value}/diff`, { against })
  } catch (err) {
    subError.value = describeError(err, '读取差异失败')
  } finally {
    subLoading.value = false
  }
}

const diffView = computed(() => (diffAgainst.value === 'trial' ? diff.value?.trial ?? null : diff.value?.baseline ?? null))

// ---------- 字段追溯与邻居 ----------
const lineageObjectId = ref('')
const lineageField = ref('')
const lineage = ref<LineageDTO | null>(null)
const neighbors = ref<Record<string, unknown>[]>([])
const neighborsObjectId = ref('')

async function loadLineage(): Promise<void> {
  if (!run.value || !lineageObjectId.value) {
    notify().notifyWarning('请输入对象 ID（实体 ID）')
    return
  }
  subLoading.value = true
  try {
    lineage.value = await client.get<LineageDTO>(`/targets/${targetId.value}/runs/${runId.value}/lineage`, {
      object_id: lineageObjectId.value,
      field: lineageField.value || undefined,
    })
  } catch (err) {
    subError.value = describeError(err, '读取字段追溯失败')
  } finally {
    subLoading.value = false
  }
}

async function loadNeighbors(): Promise<void> {
  if (!run.value || !neighborsObjectId.value) {
    notify().notifyWarning('请输入对象 ID（实体 ID）')
    return
  }
  subLoading.value = true
  try {
    const data = await client.get<{ items: Record<string, unknown>[] }>(`/targets/${targetId.value}/runs/${runId.value}/neighbors`, {
      object_id: neighborsObjectId.value,
      direction: 'out',
      limit: 50,
    })
    neighbors.value = data.items
  } catch (err) {
    subError.value = describeError(err, '读取邻居失败')
  } finally {
    subLoading.value = false
  }
}

function field(row: Record<string, unknown>, key: string): string {
  const value = row[key]
  if (value === undefined || value === null) return ''
  return typeof value === 'object' ? JSON.stringify(value) : String(value)
}

function timeText(value: string | undefined): string {
  return value ? new Date(value).toLocaleString() : '—'
}

const readbackMissing = computed(() => ({
  entities: (readback.value?.missing_entities ?? []) as string[],
  relations: (readback.value?.missing_relations ?? []) as string[],
}))

onMounted(() => {
  void loadRun()
})
</script>

<template>
  <section class="run-detail-page" data-testid="run-detail-page">
    <div class="page-head">
      <h2>同步详情 <span class="muted">{{ runId }}</span></h2>
      <span class="spacer" />
      <el-tag v-if="polling" type="warning" data-testid="polling-tag">轮询中（2s 起步，失败退避至 10s）</el-tag>
      <el-tag v-else type="info">已停止轮询</el-tag>
    </div>

    <el-alert v-if="loadError && !run" type="error" :title="loadError" :closable="false" />
    <template v-if="run">
      <!-- 轮询期间的查询失败单独呈现，不并入失败横幅。 -->
      <el-alert v-if="loadError" type="warning" :title="loadError" :closable="false" data-testid="poll-error" class="banner" />
      <el-descriptions :column="3" size="small" border class="run-head" data-testid="run-head">
        <el-descriptions-item label="种类 / 触发">{{ run.kind }} / {{ run.trigger_type }}</el-descriptions-item>
        <el-descriptions-item label="状态">{{ run.status }} · 阶段 {{ run.phase }}</el-descriptions-item>
        <el-descriptions-item label="写入状态">{{ run.write_state }}</el-descriptions-item>
        <el-descriptions-item label="目标">{{ run.workspace }}（{{ run.environment }}）· 修订 {{ run.revision }}</el-descriptions-item>
        <el-descriptions-item label="创建 / 结束">{{ timeText(run.created_at) }} / {{ timeText(run.finished_at) }}</el-descriptions-item>
        <el-descriptions-item label="错误码">{{ run.error_code || '—' }}</el-descriptions-item>
      </el-descriptions>

      <el-alert v-if="banner" :type="banner.tone" :title="banner.text" :closable="false" class="banner" :data-testid="banner.testid" />
      <el-alert v-if="failedBanner" :type="failedBanner.tone" :title="failedBanner.text" :closable="false" class="banner" :data-testid="failedBanner.testid" />

      <div class="metric-row" data-testid="run-metrics">
        <span>计划批次 {{ summary.planned_batches ?? 0 }}</span>
        <span>已确认批次 {{ summary.confirmed_batches ?? 0 }}</span>
        <span>已确认记录 {{ summary.confirmed_records ?? 0 }}</span>
        <span>实体 {{ entityTotal }}</span>
        <span>关系 {{ relationTotal }}</span>
        <span>跳过 {{ summary.skipped ?? 0 }}</span>
        <span>警告 {{ summary.warnings ?? 0 }}</span>
        <span>基线 {{ summary.has_baseline ? '已推进' : '未推进' }}</span>
      </div>

      <!-- 回读核对（AC13 载体） -->
      <div v-if="readback" class="readback" :data-testid="`readback-${readback.status}`">
        <h4>写入后回读核对：{{ readback.status === 'matched' ? '一致（matched）' : readback.status === 'mismatched' ? '不一致（mismatched）' : '不可用（unavailable）' }}</h4>
        <p>
          计划实体 {{ readback.planned_entities ?? '—' }} / 回读实体 {{ readback.readback_entities ?? '—' }}；
          计划关系 {{ readback.planned_relations ?? '—' }} / 回读关系 {{ readback.readback_relations ?? '—' }}
        </p>
        <div v-if="readback.status === 'mismatched'">
          <p class="warn-text">远端缺少以下计划对象（差异清单）：</p>
          <p v-if="readbackMissing.entities.length" data-testid="readback-missing-entities">实体：{{ readbackMissing.entities.join('、') }}</p>
          <p v-if="readbackMissing.relations.length" data-testid="readback-missing-relations">关系：{{ readbackMissing.relations.join('、') }}</p>
        </div>
        <p v-if="readback.status === 'unavailable'" class="warn-text">回读查询不可用，请人工核对远端工作空间。</p>
      </div>

      <el-tabs v-model="activeTab" @tab-change="onTabChange">
        <el-tab-pane label="步骤" name="steps">
          <el-table :data="steps" size="small" v-loading="subLoading" data-testid="steps-table">
            <el-table-column prop="seq" label="#" width="60" />
            <el-table-column prop="phase" label="阶段" width="90" />
            <el-table-column prop="source" label="来源" width="90" />
            <el-table-column prop="status" label="状态" width="90" />
            <el-table-column label="开始" width="170">
              <template #default="{ row }">{{ timeText(row.started_at) }}</template>
            </el-table-column>
            <el-table-column label="结束">
              <template #default="{ row }">{{ timeText(row.finished_at) }}</template>
            </el-table-column>
            <el-table-column label="明细">
              <template #default="{ row }">{{ row.detail ? JSON.stringify(row.detail) : '' }}</template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="批次" name="batches">
          <el-table :data="batches" size="small" v-loading="subLoading" data-testid="batches-table">
            <el-table-column prop="seq" label="#" width="60" />
            <el-table-column prop="kind" label="种类" width="100" />
            <el-table-column prop="state" label="状态" width="100" />
            <el-table-column prop="planned" label="计划" width="80" />
            <el-table-column prop="confirmed" label="确认" width="80" />
            <el-table-column prop="error_code" label="错误码" width="140" />
            <el-table-column label="发送 / 结束">
              <template #default="{ row }">{{ timeText(row.sent_at) }} / {{ timeText(row.ended_at) }}</template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="问题" name="issues">
          <el-table :data="issues" size="small" v-loading="subLoading" data-testid="issues-table">
            <el-table-column prop="level" label="级别" width="80" />
            <el-table-column prop="code" label="类型" width="170" />
            <el-table-column prop="record" label="对象" width="150" />
            <el-table-column prop="message" label="说明" />
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="写入（计划集）" name="results">
          <div class="toolbar">
            <el-radio-group v-model="resultPart" size="small" @change="loadResults">
              <el-radio-button value="entities">实体</el-radio-button>
              <el-radio-button value="relations">关系</el-radio-button>
              <el-radio-button value="elements">模型元素</el-radio-button>
            </el-radio-group>
            <el-input v-model="resultQuery" size="small" placeholder="关键词检索" class="search" @change="loadResults" />
            <el-button size="small" data-testid="results-load" @click="loadResults">检索</el-button>
          </div>
          <el-alert v-if="resultPlanned" type="info" title="以下为计划集，不是成功写入结果。" :closable="false" />
          <el-alert
            v-if="resultsTruncated"
            type="warning"
            title="数据超过读取上限，仅显示部分数据"
            :closable="false"
            data-testid="results-truncated"
          />
          <el-table :data="results" size="small" v-loading="subLoading" data-testid="results-table">
            <el-table-column label="记录">
              <template #default="{ row }">
                <span class="mono">{{ Object.entries(row).filter(([k]) => k.startsWith('__')).map(([k, v]) => `${k}=${typeof v === 'object' ? JSON.stringify(v) : v}`).join(' ') }}</span>
              </template>
            </el-table-column>
            <el-table-column label="字段">
              <template #default="{ row }">
                <span class="mono">{{ Object.entries(row).filter(([k]) => !k.startsWith('__')).map(([k, v]) => `${k}=${typeof v === 'object' ? JSON.stringify(v) : v}`).join(' ') }}</span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="差异" name="diff">
          <div class="toolbar">
            <el-radio-group :model-value="diffAgainst" size="small" @change="(v: string | number | boolean | undefined) => loadDiff(v === 'trial' ? 'trial' : 'baseline')">
              <el-radio-button value="baseline">与基线</el-radio-button>
              <el-radio-button value="trial">与试算</el-radio-button>
            </el-radio-group>
          </div>
          <template v-if="diffView">
            <p v-if="!diffView.has_baseline" class="muted" data-testid="diff-no-baseline">没有可比较的基线（还没有完整成功轮次）。</p>
            <template v-else>
              <p data-testid="diff-summary">新增 {{ diffView.added_count ?? 0 }} · 变化 {{ diffView.changed_count ?? 0 }} · 消失 {{ diffView.removed_count ?? 0 }}</p>
              <pre class="json-block">{{ JSON.stringify(diffView, null, 2) }}</pre>
            </template>
          </template>
          <p v-else class="muted">选择比较对象后加载差异。</p>
        </el-tab-pane>

        <el-tab-pane label="字段追溯" name="lineage">
          <div class="toolbar">
            <el-input v-model="lineageObjectId" size="small" placeholder="对象 ID（__entity_id__）" class="search" />
            <el-input v-model="lineageField" size="small" placeholder="字段名（可选，如 owner）" class="search" />
            <el-button size="small" data-testid="lineage-load" @click="loadLineage">查询</el-button>
          </div>
          <template v-if="lineage">
            <p>规则：{{ lineage.rule }}</p>
            <el-table :data="lineage.inputs" size="small" data-testid="lineage-table">
              <el-table-column prop="source" label="来源" width="90" />
              <el-table-column prop="record" label="记录" width="150" />
              <el-table-column prop="path" label="命中路径" />
              <el-table-column label="观测时间" width="170">
                <template #default="{ row }">{{ timeText(row.observed_at) }}</template>
              </el-table-column>
              <el-table-column prop="snapshot_id" label="快照" width="150" />
            </el-table>
          </template>
        </el-tab-pane>

        <el-tab-pane label="邻居" name="neighbors">
          <div class="toolbar">
            <el-input v-model="neighborsObjectId" size="small" placeholder="对象 ID（__entity_id__）" class="search" />
            <el-button size="small" data-testid="neighbors-load" @click="loadNeighbors">查询</el-button>
          </div>
          <el-table :data="neighbors" size="small" data-testid="neighbors-table">
            <el-table-column label="相邻实体">
              <template #default="{ row }">
                <span class="mono">{{ field(row, 'entity_id') || field(row, '__entity_id__') || JSON.stringify(row) }}</span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
      </el-tabs>

      <el-alert v-if="subError" type="error" :title="subError" :closable="false" />
    </template>
  </section>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: center;
  gap: 12px;
}
.page-head h2 {
  margin: 0 0 8px;
}
.spacer {
  flex: 1;
}
.muted {
  color: #909399;
  font-size: 12px;
}
.run-head {
  margin-bottom: 12px;
}
.banner {
  margin-bottom: 12px;
}
.metric-row {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 13px;
  color: #606266;
  margin-bottom: 12px;
}
.readback {
  border: 1px solid #ebeef5;
  border-radius: 4px;
  padding: 8px 12px;
  margin-bottom: 12px;
}
.readback h4 {
  margin: 4px 0;
}
.warn-text {
  color: #e6a23c;
}
.toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}
.search {
  width: 280px;
}
.json-block {
  background: #f7f8fa;
  border: 1px solid #ebeef5;
  border-radius: 4px;
  padding: 12px;
  font-size: 12px;
  max-height: 360px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
.mono {
  font-family: Menlo, Consolas, monospace;
  font-size: 12px;
  word-break: break-all;
}
</style>
