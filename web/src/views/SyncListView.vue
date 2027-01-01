<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { client, newIdempotencyKey } from '@/api/client'
import { describeError } from '@/api/errors'
import type { AcceptedDTO, PageDTO, RunDTO } from '@/api/types'
import { useRunStore } from '@/stores/run'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { getSourceInteractions } from './source-interactions'
import { isJobBusy, openCurrentTask } from './jobBusy'

/**
 * 同步列表（cmdb-ui.md 第 6 节）：每轮一行——时间、结论（已写入/未写入/部分写入/
 * 结果未知及原因）、每个子系统的采集结果、实体和关系的数量。结果未知优先于部分写入。
 */
const router = useRouter()
const runs = useRunStore()
const draft = useSourceDraftStore()
const notify = () => getSourceInteractions()

/** GET P/runs 游标分页上限（20 页 × 100 条，触顶显示警示不静默截断）。 */
const MAX_RUN_PAGES = 20

const loading = ref(false)
const loadError = ref('')
const truncated = ref(false)
const submitting = ref(false)

const conclusionOf = (run: RunDTO): { text: string; tone: 'ok' | 'partial' | 'unknown' | 'failed' | 'running' } => {
  if (run.status === 'queued' || run.status === 'running') return { text: '进行中', tone: 'running' }
  if (run.status === 'unknown' || run.write_state === 'unknown') {
    return { text: `结果未知（${run.error_code ?? 'WRITE_UNKNOWN'}）：优先核查，不显示为成功`, tone: 'unknown' }
  }
  if (run.status === 'partial' || run.write_state === 'partial') {
    return { text: `部分写入（失败批次 ${run.summary?.failed_seq ?? '—'}）`, tone: 'partial' }
  }
  if (run.status === 'succeeded' && run.write_state === 'complete') return { text: '已写入', tone: 'ok' }
  return { text: `未写入（${run.error_code ?? run.status}）`, tone: 'failed' }
}

const entityTotal = (run: RunDTO): number => Object.values(run.summary?.entity_counts ?? {}).reduce((a: number, b) => a + Number(b), 0)
const relationTotal = (run: RunDTO): number => Object.values(run.summary?.relation_counts ?? {}).reduce((a: number, b) => a + Number(b), 0)

const sourceSummary = (run: RunDTO): string =>
  (run.sources ?? []).map((s) => `${s.source}${s.ok === false ? ' 失败' : s.count !== undefined ? ` ${s.count} 条` : ''}`).join('、')

/** 列表读取走 GET P/runs 的 limit/cursor 游标分页（架构 §2.2 列表分页约定），直到取完。 */
async function loadRuns(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    await draft.bootstrap()
    if (!draft.targetId) {
      loadError.value = draft.bootstrapError || '没有活动目标'
      return
    }
    const items: RunDTO[] = []
    let cursor: string | undefined
    let overLimit = false
    for (let page = 0; page < MAX_RUN_PAGES; page++) {
      const data = await client.get<PageDTO<RunDTO>>(`/targets/${draft.targetId}/runs`, { kind: 'sync', limit: 100, cursor })
      items.push(...data.items)
      if (!data.next_cursor) {
        overLimit = false
        break
      }
      cursor = data.next_cursor
      overLimit = true
    }
    truncated.value = overLimit
    runs.setSyncRuns(items)
  } catch (err) {
    loadError.value = describeError(err, '读取同步记录失败')
  } finally {
    loading.value = false
  }
}

/** 立即同步：与输入页写入按钮同一个动作（entry=manual）。 */
async function syncNow(): Promise<void> {
  const workspace = draft.workspace
  if (!workspace) {
    notify().notifyError('没有活动目标，请先在设置页登记并激活目标')
    return
  }
  const confirmed = await getSourceInteractions().confirmWrite({ workspace, trialEntities: 0, trialRelations: 0 })
  if (confirmed === null) return
  if (confirmed !== workspace) {
    notify().notifyError(`输入的名称与目标工作空间「${workspace}」不一致，未提交`)
    return
  }
  submitting.value = true
  try {
    await draft.bootstrap()
    const accepted = await client.post<AcceptedDTO>(
      `/targets/${draft.targetId}/sync-runs`,
      { entry: 'manual', confirm_workspace: confirmed },
      `"${draft.targetRevision}"`,
      { 'Idempotency-Key': newIdempotencyKey() },
    )
    await router.push(`/sync/${accepted.run_id}`)
  } catch (err) {
    // 409 JOB_BUSY：提供「查看当前任务」入口（定位进行中 run 跳详情，无可定位跳列表）。
    if (isJobBusy(err)) {
      void openCurrentTask(router, draft.targetId)
      return
    }
    notify().notifyError(describeError(err, '提交同步失败'))
  } finally {
    submitting.value = false
  }
}

function openDetail(run: RunDTO): void {
  void router.push(`/sync/${run.id}`)
}

function timeText(run: RunDTO): string {
  return run.created_at ? new Date(run.created_at).toLocaleString() : '—'
}

const rows = computed(() => runs.syncRuns)

onMounted(() => {
  void loadRuns()
})
</script>

<template>
  <section class="sync-list-page" data-testid="sync-list-page">
    <div class="page-head">
      <h2>同步</h2>
      <span class="spacer" />
      <el-button :loading="loading" data-testid="sync-reload" @click="loadRuns">刷新</el-button>
      <el-button type="primary" :loading="submitting" data-testid="sync-now" @click="syncNow">立即同步</el-button>
    </div>
    <p class="muted">五个子系统共用的同步记录。结论区分已写入、未写入、部分写入与结果未知；结果未知优先于部分写入显示，两者都不显示全量成功。</p>
    <el-alert v-if="loadError" type="error" :title="loadError" :closable="false" />
    <el-alert
      v-if="truncated"
      type="warning"
      title="数据超过读取上限，仅显示部分数据"
      :closable="false"
      data-testid="runs-truncated"
    />
    <el-table :data="rows" size="small" v-loading="loading" data-testid="sync-table" @row-click="openDetail">
      <el-table-column label="时间" width="170">
        <template #default="{ row }">{{ timeText(row) }}</template>
      </el-table-column>
      <el-table-column label="结论" min-width="240">
        <template #default="{ row }">
          <span :class="`tone-${conclusionOf(row).tone}`" :data-testid="`sync-conclusion-${row.id}`">{{ conclusionOf(row).text }}</span>
        </template>
      </el-table-column>
      <el-table-column label="子系统采集" min-width="180">
        <template #default="{ row }">{{ sourceSummary(row) }}</template>
      </el-table-column>
      <el-table-column label="实体" width="90">
        <template #default="{ row }">{{ entityTotal(row) }}</template>
      </el-table-column>
      <el-table-column label="关系" width="90">
        <template #default="{ row }">{{ relationTotal(row) }}</template>
      </el-table-column>
      <el-table-column prop="workspace" label="工作空间" width="140" />
      <el-table-column prop="trigger_type" label="触发" width="90" />
    </el-table>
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
.tone-ok {
  color: #67c23a;
}
.tone-partial {
  color: #e6a23c;
}
.tone-unknown {
  color: #f56c6c;
  font-weight: 600;
}
.tone-failed {
  color: #f56c6c;
}
.tone-running {
  color: #409eff;
}
</style>
