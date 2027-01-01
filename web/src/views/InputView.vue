<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, client, newIdempotencyKey } from '@/api/client'
import { describeError } from '@/api/errors'
import type { AcceptedDTO, DiffDTO, IssueDTO, ResultsPageDTO, RunDTO } from '@/api/types'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { useRunStore } from '@/stores/run'
import { useRunPolling } from '@/composables/useRunPolling'
import { getSourceInteractions } from './source-interactions'
import { isJobBusy, openCurrentTask } from './jobBusy'

/**
 * 输入页（cmdb-ui.md 第 5 节）：前置条件显示；试算 202 轮询；结论条与
 * 实体/关系/跳过的关系/提示与错误/写入内容页签；资格失效标「已过期」并置灰写入；
 * 「同步并写入」弹窗确认（confirm_workspace 精确匹配，前端拦截）后携带
 * Idempotency-Key 提交并跳转同步详情。
 */
const SOURCE = 'cmdb'
/** GET R/results 读取上限页数（20 页 × 100 条，触顶显示警示不静默截断）。 */
const MAX_RESULT_PAGES = 20
const router = useRouter()
const draft = useSourceDraftStore()
const runs = useRunStore()
const notify = () => getSourceInteractions()

const trialRun = ref<RunDTO | null>(null)
const trialStarting = ref(false)
const trialError = ref('')
const activeTab = ref('conclusion')

const entities = ref<Record<string, unknown>[]>([])
const relations = ref<Record<string, unknown>[]>([])
const issues = ref<IssueDTO[]>([])
const resultsLoading = ref(false)
const resultsTruncated = ref(false)
const writeLock = ref(false)

const { polling: trialPolling, start: startTrialPolling, stop: stopTrialPolling } = useRunPolling(pollTrial)

// ---------- 前置条件 ----------
const workspaceText = computed(() => draft.workspace || '未设置')
const observedAtText = computed(() => (draft.observedAt ? new Date(draft.observedAt).toLocaleString() : '—'))
const configsSaved = computed(() => draft.configsSaved)
const configTimeText = computed(() => {
  const trial = draft.latestTrial
  if (!trial) return '（以最新保存的两份配置为准）'
  return new Date(trial.created_at).toLocaleString()
})

const preconditions = computed(() => [
  { key: 'connection', ok: draft.connectionConfigured, label: '连接已配置', to: '/sources/cmdb/discover' },
  { key: 'snapshot', ok: draft.hasSnapshot, label: '已成功采集', to: '/sources/cmdb/discover' },
  { key: 'selection', ok: draft.savedSelectionIds.length > 0, label: '采集配置已保存', to: '/sources/cmdb/collect' },
  { key: 'mapping', ok: draft.savedMapping !== null, label: '映射配置已保存', to: '/sources/cmdb/mapping' },
])

// ---------- 试算资格（最近一条 kind=trial） ----------
const trialStale = computed(() => draft.trialState === 'stale')
const trialStaleReasons = computed(() => draft.latestTrial?.summary?.stale_reasons ?? [])
const canWrite = computed(() => draft.trialState === 'ok' && configsSaved.value)

const staleReasonTexts: Record<string, string> = {
  sources_not_enabled: '试算来源集合与启用来源不一致',
  blocking_errors: '试算存在阻断错误',
  model_cached: '模型离线（缓存副本），不能确认写入',
  snapshot_updated: '原始数据已更新',
  execution_revision: '配置已更新',
}

// ---------- 试算（202 → 轮询） ----------
async function startTrial(): Promise<void> {
  if (trialStarting.value || trialPolling.value) return
  trialStarting.value = true
  trialError.value = ''
  try {
    const accepted = await client.post<AcceptedDTO>(
      `/targets/${draft.targetId}/trials`,
      { sources: [SOURCE] },
      `"${draft.targetRevision}"`,
      { 'Idempotency-Key': newIdempotencyKey() },
    )
    trialRun.value = {
      id: accepted.run_id, target_id: accepted.target_id, workspace: draft.workspace, environment: draft.environment,
      revision: draft.targetRevision, trigger_type: 'manual', kind: 'trial',
      status: accepted.status, phase: 'queued', write_state: 'none', created_at: '', execution_revision: 0,
    }
    activeTab.value = 'conclusion'
    startTrialPolling()
  } catch (err) {
    // 409 JOB_BUSY：提供「查看当前任务」入口（定位进行中 run 跳详情，无可定位跳列表）。
    if (isJobBusy(err)) {
      void openCurrentTask(router, draft.targetId)
      return
    }
    notify().notifyError(describeError(err, '提交试算失败'))
  } finally {
    trialStarting.value = false
  }
}

function isFinal(run: RunDTO): boolean {
  return run.status !== 'queued' && run.status !== 'running'
}

async function pollTrial(): Promise<void> {
  if (!trialRun.value) return
  try {
    const run = await client.get<RunDTO>(`/targets/${draft.targetId}/runs/${trialRun.value.id}`)
    trialRun.value = run
    runs.upsertRun(run)
    draft.latestTrial = run
    if (isFinal(run)) {
      stopTrialPolling()
      if (run.status === 'succeeded') {
        notify().notifySuccess('试算完成')
        await loadTrialResults(run.id)
      } else {
        notify().notifyError(`试算失败（${run.error_code ?? run.status}）`)
        await loadTrialResults(run.id).catch(() => undefined)
      }
    }
  } catch (err) {
    trialError.value = describeError(err, '查询试算状态失败')
    throw err
  }
}

async function loadTrialResults(runId: string): Promise<void> {
  resultsLoading.value = true
  // 触顶警示按本轮取并值：开始时复位，entities/relations 并发读取各自累积（不互相覆盖）。
  resultsTruncated.value = false
  try {
    const [entityItems, relationItems, issueItems] = await Promise.all([
      fetchResults(runId, 'entities'),
      fetchResults(runId, 'relations'),
      client.get<{ items: IssueDTO[] }>(`/targets/${draft.targetId}/runs/${runId}/issues`, { limit: 100 }).catch(() => ({ items: [] as IssueDTO[] })),
    ])
    entities.value = entityItems
    relations.value = relationItems
    issues.value = issueItems.items
  } catch (err) {
    notify().notifyError(describeError(err, '读取试算结果失败'))
  } finally {
    resultsLoading.value = false
  }
}

/** GET R/results 计划集分页循环（part + source=cmdb 组装本子系统写入内容）；触顶置位警示。 */
async function fetchResults(runId: string, part: 'entities' | 'relations'): Promise<Record<string, unknown>[]> {
  const items: Record<string, unknown>[] = []
  let cursor = '0'
  let truncated = false
  for (let page = 0; page < MAX_RESULT_PAGES; page++) {
    const result = await client.get<ResultsPageDTO>(`/targets/${draft.targetId}/runs/${runId}/results`, {
      part, source: SOURCE, limit: 100, cursor,
    })
    items.push(...result.items)
    if (!result.next_cursor) {
      truncated = false
      break
    }
    cursor = result.next_cursor
    truncated = true
  }
  // 与 CollectView 同口径：累积置位——并发分片任一触顶即警示，后完成的一方不覆盖先完成的。
  resultsTruncated.value = resultsTruncated.value || truncated
  return items
}

// ---------- 结论条 ----------
const summary = computed(() => trialRun.value?.summary ?? {})
const entityTotal = computed(() => Object.values(summary.value.entity_counts ?? {}).reduce((a: number, b) => a + Number(b), 0))
const relationTotal = computed(() => Object.values(summary.value.relation_counts ?? {}).reduce((a: number, b) => a + Number(b), 0))
const skippedCount = computed(() => Number(summary.value.skipped ?? 0))
const errorCount = computed(() => Number(summary.value.errors ?? 0))
const warningCount = computed(() => Number(summary.value.warnings ?? 0))

const conclusion = computed(() => {
  const run = trialRun.value
  if (!run) return { tone: 'none', text: '还没有试算' }
  if (run.status !== 'succeeded') return { tone: 'error', text: `试算未成功（${run.error_code ?? run.status}）` }
  if (trialStale.value) return { tone: 'stale', text: '试算已过期：配置或数据在试算之后变了，请重新试算' }
  if (errorCount.value > 0) return { tone: 'error', text: `不能写入：有 ${errorCount.value} 个错误` }
  if (summary.value.eligible === false) return { tone: 'error', text: '不能写入：试算资格不满足' }
  return { tone: 'ok', text: '可以写入' }
})

const skippedIssues = computed(() => issues.value.filter((i) => i.code === 'RELATION_SKIPPED'))
const hintIssues = computed(() => issues.value.filter((i) => i.code !== 'RELATION_SKIPPED'))

// ---------- 写入内容（组装 JSON，标注「试算结果，未写入 uModel」） ----------
const payloadNote = { note: '试算结果，未写入 uModel' }

const entityJson = computed(() => {
  if (!trialRun.value) return ''
  return JSON.stringify({ ...payloadNote, run_id: trialRun.value.id, workspace: draft.workspace, source: SOURCE, entities: entities.value }, null, 2)
})

const relationJson = computed(() => {
  if (!trialRun.value) return ''
  return JSON.stringify({ ...payloadNote, run_id: trialRun.value.id, workspace: draft.workspace, source: SOURCE, relations: relations.value }, null, 2)
})

const payloadJson = computed(() => {
  if (!trialRun.value) return ''
  return JSON.stringify(
    {
      ...payloadNote,
      run_id: trialRun.value.id,
      workspace: draft.workspace,
      source: SOURCE,
      entities: entities.value,
      relations: relations.value,
    },
    null,
    2,
  )
})

/** 复制 JSON（clipboard API）；浏览器不允许脚本写剪贴板时降级为选中文本让用户 ⌘C。 */
async function copyJson(text: string, targetId: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    notify().notifySuccess('已复制到剪贴板')
  } catch {
    const el = document.getElementById(targetId)
    if (el) {
      const range = document.createRange()
      range.selectNodeContents(el)
      const selection = window.getSelection()
      selection?.removeAllRanges()
      selection?.addRange(range)
    }
    notify().notifyWarning('浏览器不允许脚本写剪贴板，已选中 JSON，请按 ⌘C 复制')
  }
}

function copyEntitiesJson(): void {
  void copyJson(entityJson.value, 'payload-json')
}

function copyRelationsJson(): void {
  // 降级选中独立的关系 JSON 块（payload-json 是实体+关系合并块，选中它会带上实体部分）。
  void copyJson(relationJson.value, 'relations-json')
}

function downloadJson(): void {
  const blob = new Blob([payloadJson.value], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `trial-${draft.workspace}-${SOURCE}-${trialRun.value?.id ?? 'run'}.json`
  a.click()
  URL.revokeObjectURL(url)
}

/** 记录里每个键的含义（cmdb-ui.md 5.2 折叠区）。 */
const payloadKeyHelps = [
  { key: '__domain__', text: '写入参数里的域' },
  { key: '__entity_type__', text: '实体类型' },
  { key: '__entity_id__ / id', text: 'UUIDv5，由工作空间、环境、实体类型、业务键算出；同一业务键在同一工作空间里永远是同一个 ID，所以重复写入是更新' },
  { key: '业务字段', text: '按映射配置取值，取不到的写空字符串' },
  { key: 'environment', text: '参与实体 ID 计算' },
  { key: 'source', text: '提供这条记录的子系统，多来源时按合成规则的优先级取第一个' },
  { key: 'observed_sources', text: '给出过候选的全部子系统' },
  { key: '__first_observed_time__ / __last_observed_time__', text: '本轮采集时间，再次写入时 uModel 保留第一次的' },
  { key: '__keep_alive_seconds__', text: '合成规则里按实体类型配置的秒数' },
  { key: '__method__', text: 'Update' },
]

/** 最终生效的配置（保存值；有未保存修改时注明试算按已保存配置算）。 */
const savedSelectionJson = computed(() => JSON.stringify({ include_device_ids: draft.savedSelectionIds }, null, 2))
const savedMappingJson = computed(() => (draft.savedMapping ? JSON.stringify(draft.savedMapping, null, 2) : '（未保存过映射配置）'))

// ---------- 同步并写入 ----------
async function writeNow(): Promise<void> {
  if (!canWrite.value || writeLock.value) return
  const trial = draft.latestTrial
  if (!trial) return
  const confirmed = await getSourceInteractions().confirmWrite({
    workspace: draft.workspace,
    trialEntities: entityTotal.value,
    trialRelations: relationTotal.value,
  })
  // 前端拦截：工作空间名不精确匹配不发请求，不消耗幂等键。
  if (confirmed === null) return
  if (confirmed !== draft.workspace) {
    notify().notifyError(`输入的名称与目标工作空间「${draft.workspace}」不一致，未提交`)
    return
  }
  writeLock.value = true
  try {
    const accepted = await client.post<AcceptedDTO>(
      `/targets/${draft.targetId}/sync-runs`,
      { entry: 'input', confirm_workspace: confirmed, trial_id: trial.id },
      `"${draft.targetRevision}"`,
      { 'Idempotency-Key': newIdempotencyKey() },
    )
    notify().notifySuccess('已受理，正在跳转同步详情')
    await router.push(`/sync/${accepted.run_id}`)
  } catch (err) {
    // 409 JOB_BUSY 优先于 TRIAL_STALE：撞上一轮进行中任务时给「查看当前任务」入口。
    if (isJobBusy(err)) {
      void openCurrentTask(router, draft.targetId)
      return
    }
    if (err instanceof ApiError && err.status === 409) {
      notify().notifyError(`${err.message}（TRIAL_STALE）：请重新试算后再写入`)
      return
    }
    notify().notifyError(describeError(err, '提交写入失败'))
  } finally {
    writeLock.value = false
  }
}

// ---------- 与上一轮比较 ----------
const diff = ref<DiffDTO | null>(null)
const diffLoading = ref(false)

async function loadDiff(): Promise<void> {
  if (!trialRun.value) return
  diffLoading.value = true
  try {
    diff.value = await client.get<DiffDTO>(`/targets/${draft.targetId}/runs/${trialRun.value.id}/diff`, { against: 'baseline' })
  } catch {
    diff.value = null
  } finally {
    diffLoading.value = false
  }
}

function onTabChange(tab: string | number): void {
  if (tab === 'diff' && !diff.value) void loadDiff()
}

// ---------- 表格取值 ----------
function field(row: Record<string, unknown>, key: string): string {
  const value = row[key]
  if (value === undefined || value === null) return ''
  return typeof value === 'object' ? JSON.stringify(value) : String(value)
}

const writeStateNote = computed(() => (trialRun.value ? '本页数量只是 CMDB 子系统这一部分，整轮写入数量以同步详情为准。' : ''))

onMounted(async () => {
  await draft.bootstrap()
  // 前置条件满足时恢复最近一次试算的结果（刷新页面不丢结论）。
  const latest = draft.latestTrial
  if (latest && isFinal(latest)) {
    trialRun.value = latest
    await loadTrialResults(latest.id).catch(() => undefined)
  }
})
</script>

<template>
  <section class="input-page" data-testid="input-page">
    <div class="page-head">
      <h2>CMDB · 输入</h2>
      <span class="spacer" />
      <el-button :loading="trialStarting || trialPolling" :disabled="!configsSaved || !draft.hasSnapshot" data-testid="trial-run" @click="startTrial">试算</el-button>
      <el-button type="primary" :disabled="!canWrite || writeLock" data-testid="write-now" @click="writeNow">同步并写入</el-button>
    </div>
    <div class="head-line" data-testid="preconditions-line">
      写入目标 <b data-testid="write-target">{{ workspaceText }}</b> · 数据时间 {{ observedAtText }} · 配置 {{ configTimeText }}
      <span v-if="trialPolling" class="muted">（试算进行中…）</span>
    </div>

    <div class="preconditions">
      <template v-for="p in preconditions" :key="p.key">
        <el-tag v-if="p.ok" type="success" size="small" :data-testid="`pre-ok-${p.key}`">{{ p.label }}</el-tag>
        <el-button v-else link type="warning" size="small" :data-testid="`pre-miss-${p.key}`" @click="router.push(p.to)">{{ p.label }}（去处理）</el-button>
      </template>
    </div>

    <el-alert v-if="trialError" type="error" :title="trialError" :closable="false" />
    <el-alert
      v-if="resultsTruncated"
      type="warning"
      title="数据超过读取上限，仅显示部分数据"
      :closable="false"
      data-testid="results-truncated"
    />
    <el-alert
      v-if="trialStale && trialRun"
      type="warning"
      :title="`试算已过期：${trialStaleReasons.map((r) => staleReasonTexts[r] ?? r).join('；') || '原始数据或配置已更新'}。写入已置灰，请重新试算。`"
      :closable="false"
      data-testid="trial-stale"
    />

    <el-tabs v-model="activeTab" @tab-change="onTabChange">
      <el-tab-pane label="结论" name="conclusion">
        <div class="conclusion" :class="`tone-${conclusion.tone}`" data-testid="conclusion-bar">
          结论：{{ conclusion.text }}
          <template v-if="trialRun && trialRun.status === 'succeeded' && !trialStale">
            — 实体 {{ entityTotal }} 个 · 关系 {{ relationTotal }} 条 · 跳过 {{ skippedCount }} 条 · 提示 {{ warningCount }} 条 · 错误 {{ errorCount }} 个
          </template>
        </div>
        <p class="muted">{{ writeStateNote }}</p>
        <el-button v-if="trialRun && !trialPolling" link type="primary" data-testid="reload-results" @click="loadTrialResults(trialRun.id)">刷新结果</el-button>
      </el-tab-pane>

      <el-tab-pane :label="`实体 ${entities.length}`" name="entities">
        <el-table :data="entities" size="small" v-loading="resultsLoading" data-testid="trial-entities">
          <el-table-column label="类型" width="160">
            <template #default="{ row }">{{ field(row, '__entity_type__') }}</template>
          </el-table-column>
          <el-table-column label="实体 ID" width="300">
            <template #default="{ row }">{{ field(row, '__entity_id__') }}</template>
          </el-table-column>
          <el-table-column label="名称">
            <template #default="{ row }">{{ field(row, 'display_name') }}</template>
          </el-table-column>
          <el-table-column label="来源" width="90">
            <template #default="{ row }">{{ field(row, 'source') }}</template>
          </el-table-column>
        </el-table>
        <p class="muted">计划集（GET R/results），标注为试算结果，未写入 uModel。</p>
      </el-tab-pane>

      <el-tab-pane :label="`关系 ${relations.length}`" name="relations">
        <el-table :data="relations" size="small" v-loading="resultsLoading" data-testid="trial-relations">
          <el-table-column label="起点" width="300">
            <template #default="{ row }">{{ field(row, '__src_entity_id__') }}</template>
          </el-table-column>
          <el-table-column label="关系类型" width="140">
            <template #default="{ row }">{{ field(row, '__relation_type__') }}</template>
          </el-table-column>
          <el-table-column label="终点" width="300">
            <template #default="{ row }">{{ field(row, '__dest_entity_id__') }}</template>
          </el-table-column>
          <el-table-column label="证据地址">
            <template #default="{ row }">{{ field(row, 'evidence_url') }}</template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane :label="`跳过的关系 ${skippedIssues.length}`" name="skipped">
        <el-table :data="skippedIssues" size="small" data-testid="trial-skipped">
          <el-table-column prop="record" label="关系" width="140" />
          <el-table-column prop="path" label="类型" width="120" />
          <el-table-column prop="message" label="原因" />
        </el-table>
        <p class="muted">跳过原因三种：另一端不在采集范围内；关系类型没有映射；端点组合不合法。</p>
      </el-tab-pane>

      <el-tab-pane :label="`提示与错误 ${hintIssues.length}`" name="issues">
        <el-table :data="hintIssues" size="small" data-testid="trial-issues">
          <el-table-column prop="level" label="级别" width="80" />
          <el-table-column prop="code" label="类型" width="170" />
          <el-table-column prop="record" label="对象" width="140" />
          <el-table-column prop="message" label="说明" />
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="写入内容" name="payload">
        <div class="payload-head">
          <span data-testid="payload-note">本子系统的候选数据：实体 {{ entities.length }} 条、关系 {{ relations.length }} 条。试算结果，未写入 uModel。</span>
          <el-button size="small" data-testid="copy-entities-json" @click="copyEntitiesJson">复制实体 JSON</el-button>
          <el-button size="small" data-testid="copy-relations-json" @click="copyRelationsJson">复制关系 JSON</el-button>
          <el-button size="small" data-testid="payload-download" @click="downloadJson">下载 JSON 文件</el-button>
        </div>
        <pre id="payload-json" class="json-block" data-testid="payload-json">{{ payloadJson }}</pre>
        <h5>关系 JSON</h5>
        <pre id="relations-json" class="json-block" data-testid="payload-relations-json">{{ relationJson }}</pre>
        <el-collapse class="payload-help">
          <el-collapse-item title="查看记录里每个键的含义" name="keys" data-testid="payload-keys-help">
            <dl class="key-help">
              <template v-for="help in payloadKeyHelps" :key="help.key">
                <dt>{{ help.key }}</dt>
                <dd>{{ help.text }}</dd>
              </template>
            </dl>
          </el-collapse-item>
          <el-collapse-item title="查看最终生效的配置" name="configs" data-testid="payload-configs-help">
            <p v-if="draft.hasUnsaved" class="muted" data-testid="payload-configs-note">有未保存的修改：试算按已保存的配置算。</p>
            <h5>采集配置（已保存）</h5>
            <pre class="json-block" data-testid="payload-selection-json">{{ savedSelectionJson }}</pre>
            <h5>映射配置（已保存）</h5>
            <pre class="json-block" data-testid="payload-mapping-json">{{ savedMappingJson }}</pre>
          </el-collapse-item>
        </el-collapse>
        <p class="muted">单子系统的写入内容只是本轮的一部分；整轮写入的完整数据在同步详情下载。试算按已保存的配置算。</p>
      </el-tab-pane>

      <el-tab-pane label="与上一轮比较" name="diff">
        <template v-if="diff">
          <template v-if="diff.baseline?.has_baseline">
            <p data-testid="diff-summary">
              新增 {{ diff.baseline.added_count ?? 0 }} · 变化 {{ diff.baseline.changed_count ?? 0 }} · 消失 {{ diff.baseline.removed_count ?? 0 }}
            </p>
            <pre class="json-block">{{ JSON.stringify(diff.baseline, null, 2) }}</pre>
          </template>
          <p v-else class="muted" data-testid="diff-none">还没有写入过，没有可比对的数据。</p>
        </template>
        <p v-else class="muted">{{ diffLoading ? '加载中…' : '打开本页签时加载与最近成功基线的差异。' }}</p>
      </el-tab-pane>
    </el-tabs>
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
.head-line {
  color: #606266;
  font-size: 13px;
  margin-bottom: 8px;
}
.preconditions {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
}
.muted {
  color: #909399;
  font-size: 12px;
}
.conclusion {
  padding: 12px 16px;
  border-radius: 4px;
  font-size: 14px;
  margin-bottom: 8px;
}
.tone-ok {
  background: #f0f9eb;
  color: #67c23a;
}
.tone-error {
  background: #fef0f0;
  color: #f56c6c;
}
.tone-stale {
  background: #fdf6ec;
  color: #e6a23c;
}
.tone-none {
  background: #f4f4f5;
  color: #909399;
}
.payload-head {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 8px;
  font-size: 13px;
}
.json-block {
  background: #f7f8fa;
  border: 1px solid #ebeef5;
  border-radius: 4px;
  padding: 12px;
  font-size: 12px;
  max-height: 420px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-all;
}
.payload-help {
  margin-top: 8px;
}
.key-help {
  margin: 0;
  font-size: 12px;
}
.key-help dt {
  color: #606266;
  font-family: Menlo, Consolas, monospace;
  margin-top: 6px;
}
.key-help dd {
  margin: 0 0 2px 0;
  color: #909399;
}
.payload-help h5 {
  margin: 8px 0 4px;
  font-size: 13px;
}
</style>
