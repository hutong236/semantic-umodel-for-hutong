<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, client, newIdempotencyKey } from '@/api/client'
import { describeError } from '@/api/errors'
import type {
  AcceptedDTO,
  CheckDTO,
  ConnectionDTO,
  RecordsPageDTO,
  RunDTO,
} from '@/api/types'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { useRunStore } from '@/stores/run'
import { useRunPolling } from '@/composables/useRunPolling'
import { getSourceInteractions } from './source-interactions'
import { isJobBusy, openCurrentTask } from './jobBusy'
import CatalogTable, { type CatalogColumn, type CatalogFilter } from '@/components/CatalogTable.vue'

/**
 * 发现页（cmdb-ui.md 第 2 节）：连接表单/弹窗、测试连接、立即采集（202 轮询）、
 * 七份原始数据只读页签（页签名带条数、行详情、筛选、无任何修改入口）。
 */
const SOURCE = 'cmdb'
/** records 读取上限页数（50 页 × 100 条，契约禁止静默截断，触顶显示警示）。 */
const MAX_RECORD_PAGES = 50
const router = useRouter()
const draft = useSourceDraftStore()
const runs = useRunStore()
const notify = () => getSourceInteractions()

// ---------- 连接表单 ----------
interface ConnectionForm {
  url: string
  auth: 'login' | 'none'
  username: string
  password: string
  login_path: string
  token_path: string
  timeout_seconds: number
  retries: number
}

const defaultForm = (): ConnectionForm => ({
  url: '',
  auth: 'login',
  username: '',
  password: '',
  login_path: '/api/v1/auth/login',
  token_path: 'data.token',
  timeout_seconds: 20,
  retries: 3,
})

const form = reactive<ConnectionForm>(defaultForm())
const formErrors = reactive<Record<string, string>>({})
const dialogVisible = ref(false)
const savingConnection = ref(false)

function validateForm(): boolean {
  formErrors.url = ''
  formErrors.username = ''
  formErrors.password = ''
  formErrors.login_path = ''
  formErrors.timeout_seconds = ''
  formErrors.retries = ''
  let ok = true
  const url = form.url.trim()
  if (!/^https?:\/\/.+/.test(url)) {
    formErrors.url = '请输入合法的 http 或 https 地址'
    ok = false
  }
  if (form.auth === 'login') {
    if (!form.username.trim() && !draft.credential.configured) {
      formErrors.username = '认证方式为登录时用户名必填'
      ok = false
    }
    if (!form.password && !draft.credential.configured) {
      formErrors.password = '认证方式为登录时密码必填'
      ok = false
    }
  }
  if (!form.login_path.startsWith('/')) {
    formErrors.login_path = '登录接口要以 / 开头'
    ok = false
  }
  if (!(form.timeout_seconds > 0)) {
    formErrors.timeout_seconds = '超时要大于 0'
    ok = false
  }
  if (form.retries < 0 || form.retries > 10) {
    formErrors.retries = '重试次数介于 0 到 10'
    ok = false
  }
  return ok
}

function toConnectionPayload(): ConnectionDTO {
  return {
    url: form.url.trim(),
    auth: form.auth,
    timeout_seconds: form.timeout_seconds,
    retries: form.retries,
    options: { login_path: form.login_path, token_path: form.token_path },
  }
}

function fillFormFromConnection(): void {
  const c = draft.connection
  if (!c) {
    Object.assign(form, defaultForm())
    return
  }
  form.url = c.url
  form.auth = c.auth === 'none' ? 'none' : 'login'
  form.login_path = String(c.options?.['login_path'] ?? '/api/v1/auth/login')
  form.token_path = String(c.options?.['token_path'] ?? 'data.token')
  form.timeout_seconds = c.timeout_seconds
  form.retries = c.retries
  form.username = ''
  form.password = ''
}

async function saveConnection(): Promise<void> {
  if (!validateForm()) return
  // 逐字段语义：用户名框留空表示「保持不变」；填了用户名就必须同时输入密码，
  // 否则改动会被静默丢弃——这里显式阻止提交（cmdb-ui.md 2.1 密码不回显，无法 diff 旧用户名）。
  if (form.auth === 'login' && form.username.trim() !== '' && !form.password) {
    formErrors.password = '修改用户名需同时输入密码'
    notify().notifyError(formErrors.password)
    return
  }
  savingConnection.value = true
  try {
    // If-Match 用目标修订（未配置过连接时同样必填，缺失 428）。
    const ifMatch = draft.connectionETag || `"${draft.targetRevision}"`
    const revision = await client.put<{ revision: number }>(
      `/targets/${draft.targetId}/sources/${SOURCE}/connection`,
      toConnectionPayload(),
      ifMatch,
    )
    // 凭据单独保存（不进 connection；保存后只显示已设置掩码，不回显明文）。
    // 用户名留空且密码留空 → 凭据保持不变，跳过凭据 PUT。
    if (form.auth === 'login' && form.password) {
      await client.put<{ revision: number }>(
        `/targets/${draft.targetId}/credentials/${SOURCE}`,
        { username: form.username, password: form.password },
        `"${revision.revision}"`,
      )
    }
    notify().notifySuccess('已保存')
    await Promise.all([draft.loadConnection(), draft.loadCredential()])
    dialogVisible.value = false
  } catch (err) {
    if (err instanceof ApiError && err.status === 412) {
      notify().notifyError('连接已被他人修改，已重新读取最新版本，请核对后再保存')
      await draft.loadConnection()
      fillFormFromConnection()
      return
    }
    notify().notifyError(describeError(err, '保存连接失败'))
  } finally {
    savingConnection.value = false
  }
}

// ---------- 测试连接（不保存） ----------
const testing = ref(false)
const testResult = ref<CheckDTO | null>(null)

async function testConnection(): Promise<void> {
  if (!validateForm()) return
  testing.value = true
  testResult.value = null
  try {
    const credentials = form.auth === 'login' && (form.username || form.password)
      ? { username: form.username, password: form.password }
      : undefined
    const result = await client.post<CheckDTO>(
      `/targets/${draft.targetId}/sources/${SOURCE}/test`,
      credentials ? { connection: toConnectionPayload(), credentials } : { connection: toConnectionPayload() },
    )
    testResult.value = result
  } catch (err) {
    notify().notifyError(describeError(err, '测试连接失败'))
  } finally {
    testing.value = false
  }
}

const testResultText = computed(() => {
  const result = testResult.value
  if (!result) return ''
  if (result.ok) {
    const ms = result.latency_ms !== undefined ? `（用时 ${result.latency_ms} 毫秒）` : ''
    return `连接成功${ms}`
  }
  const issue = result.issues[0]
  return issue ? `连接失败：${issue.message}` : '连接失败'
})

// ---------- 立即采集（202 → 轮询 GET R 至终态） ----------
const collectRun = ref<RunDTO | null>(null)
const collectError = ref('')
const collecting = ref(false)

const { polling: collectPolling, start: startCollectPolling, stop: stopCollectPolling } = useRunPolling(pollCollect)

function isFinal(run: RunDTO): boolean {
  return run.status !== 'queued' && run.status !== 'running'
}

async function pollCollect(): Promise<void> {
  if (!collectRun.value) return
  try {
    const run = await client.get<RunDTO>(`/targets/${draft.targetId}/runs/${collectRun.value.id}`)
    collectRun.value = run
    runs.upsertRun(run)
    if (isFinal(run)) {
      stopCollectPolling()
      if (run.status === 'succeeded') {
        collectError.value = ''
        notify().notifySuccess('采集成功')
        // 页头「上次采集用时」以本轮（含 started_at/finished_at）为准。
        draft.lastCollect = run
        await Promise.all([draft.loadSnapshot(), draft.loadLatestTrial()])
      } else {
        // 采集失败：原始数据仍是上一次成功的快照，页头照常显示它的数据时间并标红原因。
        collectError.value = failureReason(run)
        notify().notifyError('采集失败')
        await draft.loadSnapshot().catch(() => undefined)
      }
    }
  } catch (err) {
    collectError.value = describeError(err, '查询采集状态失败')
    throw err // 连续失败交给轮询退避
  }
}

function failureReason(run: RunDTO): string {
  const detail = run.sources?.[0]?.detail
  const reason = detail && typeof detail['reason'] === 'string' ? (detail['reason'] as string) : ''
  const message = typeof run.summary?.['error'] === 'string' ? (run.summary['error'] as string) : ''
  return run.error_code ? `${run.error_code}${message ? `：${message}` : reason ? `：${reason}` : ''}` : message || reason || '采集失败'
}

async function collectNow(): Promise<void> {
  if (collecting.value || collectPolling.value) return
  collecting.value = true
  collectError.value = ''
  try {
    const accepted = await client.post<AcceptedDTO>(
      `/targets/${draft.targetId}/sources/${SOURCE}/collections`,
      undefined,
      `"${draft.targetRevision}"`,
      { 'Idempotency-Key': newIdempotencyKey() },
    )
    collectRun.value = {
      id: accepted.run_id, target_id: accepted.target_id, workspace: draft.workspace, environment: draft.environment,
      revision: draft.targetRevision, trigger_type: 'manual', kind: 'collection',
      status: accepted.status, phase: 'queued', write_state: 'none', created_at: '', execution_revision: 0,
    }
    startCollectPolling()
  } catch (err) {
    // 409 JOB_BUSY：提供「查看当前任务」入口（定位进行中 run 跳详情，无可定位跳列表）。
    if (isJobBusy(err)) {
      void openCurrentTask(router, draft.targetId)
      return
    }
    notify().notifyError(describeError(err, '提交采集失败'))
  } finally {
    collecting.value = false
  }
}

// ---------- 七份原始数据页签 ----------
interface KindTab {
  kind: string
  label: string
  columns: CatalogColumn[]
  filters?: CatalogFilter[]
}

const deviceText = (row: Record<string, unknown>, key: string): string => {
  const value = row[key]
  return value === undefined || value === null ? '' : String(value)
}

const fvCount = (row: Record<string, unknown>): string => {
  const fv = row['field_values']
  if (fv && typeof fv === 'object') return String(Object.keys(fv as Record<string, unknown>).length)
  return '0'
}

// ---------- 派生计数列（cmdb-ui.md 2.3 列定义保真；数据均取自已加载的原始记录，不改后端） ----------
/** 设备页签「采集范围」：是否在已保存的采集配置里。 */
const collectScopeText = (row: Record<string, unknown>): string =>
  draft.savedSelectionIds.includes(Number(row['id'])) ? '是' : '否'

const deviceCountByModel = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const d of kindRows.value['devices'] ?? []) {
    const key = String(d['model_id'] ?? '')
    counts[key] = (counts[key] ?? 0) + 1
  }
  return counts
})

const deviceCountByCategory = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const d of kindRows.value['devices'] ?? []) {
    const key = String(d['model_category'] ?? '')
    counts[key] = (counts[key] ?? 0) + 1
  }
  return counts
})

const relationCountByType = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const r of kindRows.value['relations'] ?? []) {
    const key = String(r['relation_type'] ?? '')
    counts[key] = (counts[key] ?? 0) + 1
  }
  return counts
})

const tabs: KindTab[] = [
  {
    kind: 'devices',
    label: '设备',
    columns: [
      { key: 'id', label: 'ID', width: 70 },
      { key: 'name', label: '名称' },
      { key: 'cmdb_id', label: '业务编号' },
      { key: 'model_name', label: '模型' },
      { key: 'model_category', label: '类别' },
      { key: 'status', label: '状态', width: 80 },
      { key: 'fv_count', label: '有值字段', width: 80, text: fvCount },
      { key: 'collect_scope', label: '采集范围', width: 80, text: collectScopeText },
    ],
    filters: [
      { key: 'keyword', label: '关键词', kind: 'keyword' },
      { key: 'model_name', label: '模型', kind: 'equal' },
      { key: 'model_category', label: '类别', kind: 'equal' },
      { key: 'status', label: '状态', kind: 'equal' },
    ],
  },
  {
    kind: 'device_models',
    label: '设备模型',
    columns: [
      { key: 'id', label: 'ID', width: 70 },
      { key: 'name', label: '名称' },
      { key: 'code', label: '编码' },
      { key: 'category', label: '类别' },
      { key: 'fields_count', label: '字段数', width: 80, text: (row) => String((row['fields'] as unknown[] | undefined)?.length ?? 0) },
      { key: 'devices_count', label: '设备数', width: 80, text: (row) => String(deviceCountByModel.value[String(row['id'])] ?? 0) },
    ],
    filters: [
      { key: 'keyword', label: '关键词', kind: 'keyword' },
      { key: 'category', label: '类别', kind: 'equal' },
    ],
  },
  {
    kind: 'common_fields',
    label: '通用字段',
    columns: [
      { key: 'name', label: '字段名' },
      { key: 'label', label: '显示名' },
      { key: 'type', label: '类型' },
    ],
  },
  {
    kind: 'category_tree',
    label: '模型分类',
    columns: [
      { key: 'code', label: '编码' },
      { key: 'name', label: '名称' },
      { key: 'devices_count', label: '设备数', width: 80, text: (row) => String(deviceCountByCategory.value[String(row['code'])] ?? 0) },
    ],
  },
  {
    kind: 'relation_types',
    label: '关系类型',
    columns: [
      { key: 'code', label: '编码' },
      { key: 'name', label: '名称' },
      { key: 'is_active', label: '启用', width: 70, text: (row) => (row['is_active'] ? '是' : '否') },
      { key: 'relations_count', label: '关系数', width: 80, text: (row) => String(relationCountByType.value[String(row['code'])] ?? 0) },
    ],
  },
  {
    kind: 'relations',
    label: '设备关系',
    columns: [
      { key: 'id', label: '关系 ID', width: 80 },
      { key: 'relation_type', label: '类型' },
      { key: 'source_device_id', label: '起点设备', width: 90 },
      { key: 'target_device_id', label: '终点设备', width: 90 },
      { key: 'status', label: '状态', width: 80 },
    ],
    filters: [
      { key: 'keyword', label: '起点或终点', kind: 'keyword' },
      { key: 'relation_type', label: '类型', kind: 'equal' },
    ],
  },
  {
    kind: 'field_catalog',
    label: '字段目录',
    columns: [
      { key: 'name', label: '字段名' },
      { key: 'label', label: '显示名' },
      { key: 'type', label: '类型' },
      { key: 'group', label: '来源' },
      { key: 'models', label: '模型数', width: 80 },
      { key: 'devices', label: '设备数', width: 80 },
    ],
    filters: [{ key: 'keyword', label: '关键字', kind: 'keyword' }],
  },
]

const activeTab = ref('devices')
const kindRows = ref<Record<string, Record<string, unknown>[]>>({})
const kindTruncated = ref<Record<string, boolean>>({})
const kindLoading = ref(false)
const kindError = ref('')
const detailRow = ref<Record<string, unknown> | null>(null)
const detailVisible = ref(false)

const activeKindDef = computed(() => tabs.find((t) => t.kind === activeTab.value) ?? tabs[0]!)

function tabCount(tab: KindTab): number {
  if (tab.kind === 'field_catalog') return draft.snapshot?.catalog?.items?.length ?? 0
  return draft.snapshotCounts[tab.kind] ?? kindRows.value[tab.kind]?.length ?? 0
}

function equalOptions(kind: string, key: string): { label: string; value: string }[] {
  const rows = kindRows.value[kind] ?? []
  return [...new Set(rows.map((row) => String(row[key] ?? '')).filter((v) => v !== ''))].map((v) => ({ label: v, value: v }))
}

async function loadKind(kind: string): Promise<void> {
  if (!draft.snapshot || kindRows.value[kind]) return
  if (kind === 'field_catalog') return // 字段目录已随 GET S/snapshot 返回
  kindLoading.value = true
  kindError.value = ''
  try {
    kindRows.value[kind] = await fetchAllKind(kind)
  } catch (err) {
    kindError.value = describeError(err, '读取记录失败')
  } finally {
    kindLoading.value = false
  }
}

/** records 分页循环：limit=100 翻游标直到取完；触到 50 页读取上限时置位警示（不再静默截断）。 */
async function fetchAllKind(kind: string): Promise<Record<string, unknown>[]> {
  const items: Record<string, unknown>[] = []
  let cursor = '0'
  let truncated = false
  for (let page = 0; page < MAX_RECORD_PAGES; page++) {
    const result = await client.get<RecordsPageDTO>(
      `/targets/${draft.targetId}/sources/${SOURCE}/snapshots/${draft.snapshot?.id}/records`,
      { kind, limit: 100, cursor },
    )
    items.push(...result.items)
    if (!result.next_cursor) {
      truncated = false
      break
    }
    cursor = result.next_cursor
    truncated = true
  }
  kindTruncated.value[kind] = truncated
  return items
}

function onTabChange(kind: string | number): void {
  void loadKind(String(kind))
}

function openDetail(row: Record<string, unknown>): void {
  detailRow.value = row
  detailVisible.value = true
}

function deviceRelationsOf(row: Record<string, unknown>): Record<string, unknown>[] {
  const id = deviceText(row, 'id')
  const relations = kindRows.value['relations'] ?? []
  return relations.filter((r) => deviceText(r, 'source_device_id') === id || deviceText(r, 'target_device_id') === id)
}

function deviceNameOf(id: string): string {
  const device = (kindRows.value['devices'] ?? []).find((d) => deviceText(d, 'id') === id)
  return device ? deviceText(device, 'name') : id
}

/** 设备关系行详情的两端「模型」：名称（模型名），设备不在已加载数据时回退为 id。 */
function deviceLabelOf(id: string): string {
  const device = (kindRows.value['devices'] ?? []).find((d) => deviceText(d, 'id') === id)
  if (!device) return id
  const model = deviceText(device, 'model_name')
  return model ? `${deviceText(device, 'name')}（${model}）` : deviceText(device, 'name')
}

function fvEntries(row: Record<string, unknown>): { name: string; label: string; type: string; value: unknown }[] {
  const fv = (row['field_values'] ?? {}) as Record<string, unknown>
  const catalog = draft.snapshot?.catalog?.items ?? []
  return Object.entries(fv).map(([name, value]) => {
    const meta = catalog.find((c) => c.name === name)
    return { name, label: meta?.label ?? name, type: meta?.type ?? '', value }
  })
}

function catalogRows(): Record<string, unknown>[] {
  return (draft.snapshot?.catalog?.items ?? []) as unknown as Record<string, unknown>[]
}

const deviceFilterOptions = computed(() => ({
  model_name: equalOptions('devices', 'model_name'),
  model_category: equalOptions('devices', 'model_category'),
  status: equalOptions('devices', 'status'),
}))

const observedAtText = computed(() => {
  const at = draft.observedAt
  return at ? new Date(at).toLocaleString() : '—'
})

/** 页头「上次采集用时」（cmdb-ui.md 2.2）：最近成功采集 run 的 started_at→finished_at。 */
const lastCollectDurationText = computed(() => {
  const run = draft.lastCollect
  if (!run || run.status !== 'succeeded' || !run.started_at || !run.finished_at) return ''
  const ms = new Date(run.finished_at).getTime() - new Date(run.started_at).getTime()
  if (!Number.isFinite(ms) || ms < 0) return ''
  const sec = Math.round(ms / 1000)
  return sec >= 60 ? `${Math.floor(sec / 60)} 分 ${sec % 60} 秒` : `${sec} 秒`
})

/** 当前页签记录读取触顶警示。 */
const activeTabTruncated = computed(() => kindTruncated.value[activeTab.value] === true)

const collectStatusText = computed(() => {
  const run = collectRun.value
  if (!run) return ''
  if (collectPolling.value) return `采集中（${phaseText(run.phase)}）…`
  return ''
})

function phaseText(phase: string): string {
  const names: Record<string, string> = {
    queued: '排队中', collect: '读取中', convert: '转换', compose: '合成', check: '复核', write: '写入', finish: '收尾',
  }
  return names[phase] ?? phase
}

function tabsFilters(tab: KindTab): CatalogFilter[] | undefined {
  if (tab.kind === 'devices') {
    return tab.filters?.map((f) => {
      if (f.key === 'model_name') return { ...f, options: deviceFilterOptions.value.model_name }
      if (f.key === 'model_category') return { ...f, options: deviceFilterOptions.value.model_category }
      if (f.key === 'status') return { ...f, options: deviceFilterOptions.value.status }
      return f
    })
  }
  if (tab.kind === 'relations') {
    return tab.filters?.map((f) => (f.key === 'relation_type' ? { ...f, options: equalOptions('relations', 'relation_type') } : f))
  }
  return tab.filters
}

/** CatalogTable 取数：字段目录走快照 catalog，其余走已加载的记录缓存。 */
function loadRowsForKind(kind: string): Promise<Record<string, unknown>[]> {
  if (kind === 'field_catalog') return Promise.resolve(catalogRows())
  return Promise.resolve(kindRows.value[kind] ?? [])
}

/**
 * loadAll 稳定引用：外层 getter 无响应式依赖（activeKindDef 在调用时才读取），computed
 * 只求值一次、引用恒定，不会触发 CatalogTable 的 loadAll watch 重复 reload；页签切换时
 * 由模板上的 `:key="activeKindDef.kind"` 重挂载表格，经 watch immediate 重新取数。
 */
const loadActiveRows = computed(() => () => loadRowsForKind(activeKindDef.value.kind))

/** reloadKey：记录异步加载完成后触发表格重新取数。 */
function reloadKeyFor(kind: string): number {
  if (kind === 'field_catalog') return draft.snapshot?.catalog?.items?.length ?? 0
  return kindRows.value[kind]?.length ?? 0
}

onMounted(async () => {
  await draft.bootstrap()
  fillFormFromConnection()
  if (draft.snapshot) void loadKind('devices')
})
</script>

<template>
  <section class="discover-page" data-testid="discover-page">
    <!-- 未配置连接：主体就是连接表单（cmdb-ui.md 2.1） -->
    <template v-if="!draft.connectionConfigured">
      <div class="page-head">
        <div class="txt">
          <h1>CMDB · 发现</h1>
          <div class="meta">先配置 CMDB 连接并测试，然后立即采集。连接保存后本表单收进「连接设置」。</div>
        </div>
      </div>
      <div class="card">
        <el-form class="connection-form" label-width="120px" data-testid="connection-form">
        <el-form-item label="CMDB 地址" :error="formErrors.url" required>
          <el-input v-model="form.url" placeholder="http(s)://…" data-testid="conn-url" />
          <div v-if="formErrors.url" class="error-text" data-testid="error-url">{{ formErrors.url }}</div>
        </el-form-item>
        <el-form-item label="认证方式" required>
          <el-radio-group v-model="form.auth" data-testid="conn-auth">
            <el-radio value="login">登录</el-radio>
            <el-radio value="none">无</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="form.auth === 'login'" label="用户名">
          <el-input v-model="form.username" data-testid="conn-username" />
          <div v-if="formErrors.username" class="error-text" data-testid="error-username">{{ formErrors.username }}</div>
        </el-form-item>
        <el-form-item v-if="form.auth === 'login'" label="密码">
          <el-input
            v-model="form.password"
            type="password"
            show-password
            :placeholder="draft.credential.configured ? '已设置（不显示明文）' : ''"
            data-testid="conn-password"
          />
          <div v-if="formErrors.password" class="error-text" data-testid="error-password">{{ formErrors.password }}</div>
        </el-form-item>
        <el-collapse>
          <el-collapse-item title="高级" name="advanced">
            <el-form-item label="登录接口" :error="formErrors.login_path">
              <el-input v-model="form.login_path" data-testid="conn-login-path" />
            </el-form-item>
            <el-form-item label="token 位置">
              <el-input v-model="form.token_path" data-testid="conn-token-path" />
            </el-form-item>
            <el-form-item label="超时（秒）" :error="formErrors.timeout_seconds">
              <el-input-number v-model="form.timeout_seconds" :min="1" data-testid="conn-timeout" />
            </el-form-item>
            <el-form-item label="重试次数" :error="formErrors.retries">
              <el-input-number v-model="form.retries" :min="0" :max="10" data-testid="conn-retries" />
            </el-form-item>
          </el-collapse-item>
        </el-collapse>
        <el-form-item>
          <el-button type="primary" :loading="savingConnection" data-testid="conn-save" @click="saveConnection">保存</el-button>
          <el-button :loading="testing" data-testid="conn-test" @click="testConnection">测试连接</el-button>
        </el-form-item>
      </el-form>
      <el-alert
        v-if="testResult"
        :type="testResult.ok ? 'success' : 'error'"
        :title="testResultText"
        :closable="false"
        data-testid="test-result"
      >
        <div v-if="!testResult.ok && testResult.issues.length">
          <div v-for="issue in testResult.issues" :key="issue.code">{{ issue.message }}</div>
        </div>
      </el-alert>
        <p class="hint">测试连接按表单登录并读取一次设备模型，不保存表单。</p>
      </div>
    </template>

    <!-- 已配置：数据视图 + 连接设置弹窗 + 立即采集 -->
    <template v-else>
      <div class="page-head">
        <div class="txt">
          <h1>CMDB · 发现</h1>
          <div class="meta" data-testid="snapshot-head">
            数据时间 {{ observedAtText }}
            <template v-if="draft.hasSnapshot"> · 上次采集成功，代次 {{ draft.snapshot?.generation }}</template>
            <template v-else> · 还没有成功采集过</template>
            <template v-if="lastCollectDurationText"> · 上次采集用时 {{ lastCollectDurationText }}</template>
          </div>
        </div>
        <div class="actions">
          <el-button data-testid="open-connection" @click="dialogVisible = true; fillFormFromConnection()">连接设置</el-button>
          <el-button type="primary" :loading="collecting || collectPolling" data-testid="collect-now" @click="collectNow">立即采集</el-button>
        </div>
      </div>
      <el-alert
        v-if="activeTabTruncated"
        type="warning"
        title="数据超过读取上限，仅显示部分数据"
        :closable="false"
        data-testid="records-truncated"
        class="collect-error"
      />
      <el-alert
        v-if="collectError"
        type="error"
        :title="`本次采集失败：${collectError}`"
        :closable="false"
        data-testid="collect-error"
        class="collect-error"
      />
      <el-alert v-if="collectStatusText" type="info" :title="collectStatusText" :closable="false" data-testid="collect-status" />

      <div class="card flush">
        <el-tabs v-model="activeTab" @tab-change="onTabChange">
        <el-tab-pane v-for="tab in tabs" :key="tab.kind" :name="tab.kind">
          <template #label>{{ tab.label }} <span class="tab-count">{{ tabCount(tab) }}</span></template>
        </el-tab-pane>
      </el-tabs>

      <CatalogTable
        v-if="activeKindDef"
        :key="activeKindDef.kind"
        :columns="activeKindDef.columns"
        :load-all="loadActiveRows"
        :reload-key="reloadKeyFor(activeKindDef.kind)"
        :total="tabCount(activeKindDef)"
        :filters="tabsFilters(activeKindDef)"
        :load-error="kindError"
        @row-click="openDetail"
      >
        <template #row-detail>
          <el-drawer v-model="detailVisible" title="记录详情" size="480px" data-testid="row-detail">
            <template v-if="detailRow">
              <!-- 设备：根字段、字段值、标签、作为起点或终点的关系 -->
              <template v-if="activeKindDef?.kind === 'devices'">
                <h4>根字段</h4>
                <el-descriptions :column="1" size="small" border>
                  <el-descriptions-item v-for="key in ['id', 'cmdb_id', 'name', 'status', 'model_id', 'model_name', 'model_category']" :key="key" :label="key">
                    {{ deviceText(detailRow, key) }}
                  </el-descriptions-item>
                </el-descriptions>
                <h4>字段值</h4>
                <el-table :data="fvEntries(detailRow)" size="small">
                  <el-table-column prop="name" label="字段名" />
                  <el-table-column prop="label" label="显示名" />
                  <el-table-column prop="type" label="类型" />
                  <el-table-column label="值">
                    <template #default="{ row }">{{ String(row.value ?? '') }}</template>
                  </el-table-column>
                </el-table>
                <h4>标签</h4>
                <p>{{ ((detailRow['tags'] as string[]) ?? []).join('、') || '（无）' }}</p>
                <h4>这台设备参与的关系</h4>
                <el-table :data="deviceRelationsOf(detailRow)" size="small">
                  <el-table-column prop="id" label="关系 ID" width="80" />
                  <el-table-column prop="relation_type" label="类型" />
                  <el-table-column label="起点">
                    <template #default="{ row }">{{ deviceNameOf(String(row.source_device_id)) }}</template>
                  </el-table-column>
                  <el-table-column label="终点">
                    <template #default="{ row }">{{ deviceNameOf(String(row.target_device_id)) }}</template>
                  </el-table-column>
                </el-table>
              </template>

              <!-- 设备模型：字段定义 -->
              <template v-else-if="activeKindDef?.kind === 'device_models'">
                <el-table :data="((detailRow['fields'] as Record<string, unknown>[]) ?? [])" size="small">
                  <el-table-column prop="name" label="字段名" />
                  <el-table-column prop="label" label="显示名" />
                  <el-table-column prop="type" label="类型" />
                  <el-table-column label="必填">
                    <template #default="{ row }">{{ row.required ? '是' : '否' }}</template>
                  </el-table-column>
                  <el-table-column label="唯一">
                    <template #default="{ row }">{{ row.unique ? '是' : '否' }}</template>
                  </el-table-column>
                </el-table>
              </template>

              <!-- 模型分类：树形 -->
              <template v-else-if="activeKindDef?.kind === 'category_tree'">
                <el-tree :data="[detailRow]" :props="{ label: 'name', children: 'children' }" default-expand-all />
              </template>

              <!-- 关系类型：说明 -->
              <template v-else-if="activeKindDef?.kind === 'relation_types'">
                <el-descriptions :column="1" size="small" border>
                  <el-descriptions-item label="编码">{{ deviceText(detailRow, 'code') }}</el-descriptions-item>
                  <el-descriptions-item label="名称">{{ deviceText(detailRow, 'name') }}</el-descriptions-item>
                  <el-descriptions-item label="启用">{{ detailRow['is_active'] ? '是' : '否' }}</el-descriptions-item>
                  <el-descriptions-item label="说明">{{ deviceText(detailRow, 'description') || '（CMDB 未提供说明）' }}</el-descriptions-item>
                </el-descriptions>
              </template>

              <!-- 设备关系：两端设备名称与模型 -->
              <template v-else-if="activeKindDef?.kind === 'relations'">
                <el-descriptions :column="1" size="small" border>
                  <el-descriptions-item label="起点">{{ deviceLabelOf(deviceText(detailRow, 'source_device_id')) }}</el-descriptions-item>
                  <el-descriptions-item label="终点">{{ deviceLabelOf(deviceText(detailRow, 'target_device_id')) }}</el-descriptions-item>
                </el-descriptions>
              </template>

              <!-- 通用字段 / 字段目录：通用描述 -->
              <template v-else>
                <el-descriptions :column="1" size="small" border>
                  <el-descriptions-item v-for="(value, key) in detailRow" :key="String(key)" :label="String(key)">
                    {{ typeof value === 'object' ? JSON.stringify(value) : String(value ?? '') }}
                  </el-descriptions-item>
                </el-descriptions>
              </template>
            </template>
          </el-drawer>
        </template>
      </CatalogTable>
      </div>
      <p class="hint">原始数据只看不改。CMDB 里有的字段，即使产品暂不使用，也原样显示。</p>
    </template>

    <!-- 连接设置弹窗（已配置时） -->
    <el-dialog v-model="dialogVisible" title="连接设置" width="560px" data-testid="connection-dialog">
      <el-form label-width="120px">
        <el-form-item label="CMDB 地址" :error="formErrors.url" required>
          <el-input v-model="form.url" data-testid="conn-url" />
        </el-form-item>
        <el-form-item label="认证方式" required>
          <el-radio-group v-model="form.auth">
            <el-radio value="login">登录</el-radio>
            <el-radio value="none">无</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="form.auth === 'login'" label="用户名" :error="formErrors.username">
          <el-input v-model="form.username" :placeholder="draft.credential.configured ? '已设置，留空保持不变' : ''" data-testid="conn-username" />
        </el-form-item>
        <el-form-item v-if="form.auth === 'login'" label="密码">
          <el-input
            v-model="form.password"
            type="password"
            show-password
            :placeholder="draft.credential.configured ? '已设置（不显示明文）' : ''"
            data-testid="conn-password"
          />
          <div v-if="formErrors.password" class="error-text" data-testid="error-password">{{ formErrors.password }}</div>
        </el-form-item>
        <el-form-item label="登录接口" :error="formErrors.login_path">
          <el-input v-model="form.login_path" />
        </el-form-item>
        <el-form-item label="token 位置">
          <el-input v-model="form.token_path" />
        </el-form-item>
        <el-form-item label="超时（秒）" :error="formErrors.timeout_seconds">
          <el-input-number v-model="form.timeout_seconds" :min="1" />
        </el-form-item>
        <el-form-item label="重试次数" :error="formErrors.retries">
          <el-input-number v-model="form.retries" :min="0" :max="10" />
        </el-form-item>
      </el-form>
      <!-- 测试连接结果渲染在弹窗内部（不落在弹窗外的页面层）。 -->
      <el-alert
        v-if="testResult"
        :type="testResult.ok ? 'success' : 'error'"
        :title="testResultText"
        :closable="false"
        data-testid="test-result"
      />
      <template #footer>
        <el-button :loading="testing" data-testid="conn-test" @click="testConnection">测试连接</el-button>
        <el-button type="primary" :loading="savingConnection" data-testid="conn-save" @click="saveConnection">保存</el-button>
      </template>
    </el-dialog>
  </section>
</template>

<style scoped>
.collect-error {
  margin-bottom: 8px;
}
.tab-count {
  margin-left: 4px;
  color: var(--muted);
  font-size: 12px;
}
.hint {
  color: var(--muted);
  font-size: 12px;
}
.connection-form {
  max-width: 560px;
}
.error-text {
  color: var(--danger);
  font-size: 12px;
}
</style>
