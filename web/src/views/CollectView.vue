<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, client, getWithETag } from '@/api/client'
import { describeError } from '@/api/errors'
import type { RecordsPageDTO, VersionDTO } from '@/api/types'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { getSourceInteractions } from './source-interactions'
import CatalogTable, { type CatalogColumn, type CatalogFilter } from '@/components/CatalogTable.vue'

/**
 * 采集配置页（cmdb-ui.md 第 3 节）：复选表格勾选设备，右侧已选清单、按实体类型
 * 计数与相关关系统计；保存校验非空、发送 If-Match；412 保留草稿并展示服务端差异。
 */
const SOURCE = 'cmdb'
/** records 读取上限页数（50 页 × 100 条，契约禁止静默截断，触顶显示警示）。 */
const MAX_RECORD_PAGES = 50
const router = useRouter()
const draft = useSourceDraftStore()
const notify = () => getSourceInteractions()

const devices = ref<Record<string, unknown>[]>([])
const relations = ref<Record<string, unknown>[]>([])
const loading = ref(false)
const loadError = ref('')
const saving = ref(false)
const savedMessage = ref('')
const selectionSavedAt = ref('')
const recordsTruncated = ref(false)

const deviceText = (row: Record<string, unknown>, key: string): string => {
  const value = row[key]
  return value === undefined || value === null ? '' : String(value)
}

const columns: CatalogColumn[] = [
  { key: 'id', label: 'ID', width: 70 },
  { key: 'name', label: '名称' },
  { key: 'model_name', label: '模型' },
  { key: 'model_category', label: '类别' },
  { key: 'entity_type', label: '实体类型', text: (row) => entityTypeOf(row) },
]

const filters: CatalogFilter[] = [
  { key: 'keyword', label: '关键词', kind: 'keyword' },
  { key: 'model_name', label: '模型', kind: 'equal' },
  { key: 'model_category', label: '类别', kind: 'equal' },
]

/**
 * 实体类型列三态（BUG-7 消歧），只按已保存映射计算（草稿仅触发提示，不参与取值）：
 * 无任何已保存映射规则 → 「未映射」（配置缺口，右侧标签走 info 灰）；
 * 有已保存映射 → 命中规则显示实体类型名；显式规则或默认行不转换 → 「不转换」（有意决策）。
 */
function entityTypeOf(row: Record<string, unknown>): string {
  const mapping = draft.savedMapping
  if (!mapping || (mapping.entities?.length ?? 0) === 0) return '未映射'
  const modelId = deviceText(row, 'model_id')
  const entry = mapping.entities?.find((e) => e.record === modelId) ?? mapping.entities?.find((e) => e.record === '*')
  return entry?.entityType ? entry.entityType : '不转换'
}

const selectedIds = computed({
  get: () => draft.selectionIds,
  set: (ids: number[]) => {
    draft.selectionIds = ids
  },
})

const selectedDevices = computed(() =>
  draft.selectionIds.map((id) => devices.value.find((d) => Number(d['id']) === id)).filter((d): d is Record<string, unknown> => d !== undefined),
)

/** 已选但不在原始数据里的设备（允许保存，转换时跳过并在结果里报告）。 */
const missingDevices = computed(() => draft.selectionIds.filter((id) => !devices.value.some((d) => Number(d['id']) === id)))

/** 按实体类型计数。 */
const countByType = computed(() => {
  const counts: Record<string, number> = {}
  for (const device of selectedDevices.value) {
    const type = entityTypeOf(device)
    counts[type] = (counts[type] ?? 0) + 1
  }
  return counts
})

const selectedSummary = computed(() => {
  const parts = Object.entries(countByType.value).map(([type, n]) => `${type} ${n}`)
  return parts.length > 0 ? parts.join('、') : '未勾选'
})

/** 相关关系统计：两端都涉及已选设备，另一端不在范围内的列出清单。 */
const relationStats = computed(() => {
  const chosen = new Set(draft.selectionIds)
  let bothIn = 0
  const otherOut: Record<string, unknown>[] = []
  for (const rel of relations.value) {
    const src = Number(rel['source_device_id'])
    const dst = Number(rel['target_device_id'])
    if (chosen.has(src) && chosen.has(dst)) bothIn += 1
    else if (chosen.has(src) || chosen.has(dst)) otherOut.push(rel)
  }
  return { total: bothIn + otherOut.length, bothIn, otherOut }
})

function deviceName(id: number | string): string {
  const device = devices.value.find((d) => Number(d['id']) === Number(id))
  return device ? deviceText(device, 'name') : String(id)
}

const observedAtText = computed(() => (draft.observedAt ? new Date(draft.observedAt).toLocaleString() : '—'))
const savedAtText = computed(() => (selectionSavedAt.value ? new Date(selectionSavedAt.value).toLocaleString() : '未保存过'))

/** 服务端版本差异（412 后展示）。 */
const serverDiff = computed(() => {
  if (!draft.selectionConflict) return null
  const serverIds = draft.serverSelectionIds
  const added = serverIds.filter((id) => !draft.selectionIds.includes(id))
  const removed = draft.selectionIds.filter((id) => !serverIds.includes(id))
  return { serverIds, added, removed }
})

async function saveSelection(): Promise<void> {
  savedMessage.value = ''
  // 前端校验：不能为空（设备 id 不重复由复选天然保证，仍兜底去重）。
  if (draft.selectionIds.length === 0) {
    notify().notifyWarning('采集配置不能为空：请先勾选设备')
    return
  }
  const unique = [...new Set(draft.selectionIds)]
  if (unique.length !== draft.selectionIds.length) {
    notify().notifyWarning('设备 id 有重复，已去重后保存')
    draft.selectionIds = unique
  }
  saving.value = true
  try {
    const revision = await client.put<{ revision: number }>(
      `/targets/${draft.targetId}/sources/${SOURCE}/selection`,
      { include_device_ids: unique },
      draft.selectionETag || `"${draft.targetRevision}"`,
    )
    draft.markSelectionSaved(revision.revision, unique)
    savedMessage.value = `已保存，共 ${unique.length} 台`
    notify().notifySuccess(savedMessage.value)
    await loadSavedAt()
    if (missingDevices.value.length > 0) {
      notify().notifyWarning(`以下设备不在原始数据里，转换时会跳过并在结果中报告：${missingDevices.value.join('、')}`)
    }
  } catch (err) {
    if (err instanceof ApiError && (err.status === 412 || err.status === 409)) {
      // 草稿勾选状态保留，重读服务端版本并展示差异。
      try {
        const { data, etag } = await getWithETag<{ include_device_ids: number[] }>(`/targets/${draft.targetId}/sources/${SOURCE}/selection`)
        draft.serverSelectionIds = data.include_device_ids ?? []
        if (etag) draft.selectionETag = etag
      } catch {
        draft.serverSelectionIds = []
      }
      draft.selectionConflict = `保存冲突（${err.code}）：${err.message}。草稿已保留，服务端当前勾选见下方差异。`
      notify().notifyError(draft.selectionConflict)
      return
    }
    notify().notifyError(describeError(err, '保存采集配置失败'))
  } finally {
    saving.value = false
  }
}

async function loadSavedAt(): Promise<void> {
  try {
    const data = await client.get<{ items: VersionDTO[] }>(`/targets/${draft.targetId}/versions`, { component: 'selection', source: SOURCE, limit: 1 })
    selectionSavedAt.value = data.items[0]?.created_at ?? ''
  } catch {
    selectionSavedAt.value = ''
  }
}

async function loadRecords(): Promise<void> {
  if (!draft.snapshot) return
  loading.value = true
  loadError.value = ''
  recordsTruncated.value = false
  try {
    const [deviceItems, relationItems] = await Promise.all([
      fetchAllKind('devices'),
      fetchAllKind('relations'),
    ])
    devices.value = deviceItems
    relations.value = relationItems
    // StageNav 的相关关系指标随草稿实时更新。
    draft.relationStats = {
      total: relationStats.value.total,
      bothIn: relationStats.value.bothIn,
      otherOut: relationStats.value.otherOut.length,
    }
  } catch (err) {
    loadError.value = describeError(err, '读取原始数据失败')
  } finally {
    loading.value = false
  }
}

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
  // 并发取多种 kind：任一触顶即置位（取并集，不复位单个 kind 的结果）。
  recordsTruncated.value = recordsTruncated.value || truncated
  return items
}

function goMapping(): void {
  void router.push('/sources/cmdb/mapping')
}

/** CatalogTable 取数：设备行来自已加载缓存。 */
function loadDevices(): Promise<Record<string, unknown>[]> {
  return Promise.resolve(devices.value)
}

function goInput(): void {
  void router.push('/sources/cmdb/input')
}

onMounted(async () => {
  await draft.bootstrap()
  await loadSavedAt()
  await loadRecords()
})
</script>

<template>
  <section class="collect-page" data-testid="collect-page">
    <div class="page-head">
      <div class="txt">
        <h1>CMDB · 整理 · 采集配置</h1>
        <div class="meta" data-testid="collect-head">
          已选 {{ draft.selectionIds.length }} 台：{{ selectedSummary }}
          <template v-if="draft.hasSnapshot"> · 数据时间 {{ observedAtText }} · 配置保存时间 {{ savedAtText }}</template>
        </div>
      </div>
      <div class="actions">
        <el-button type="primary" :loading="saving" :disabled="!draft.hasSnapshot" data-testid="selection-save" @click="saveSelection">保存</el-button>
      </div>
    </div>

    <el-alert
      v-if="!draft.hasSnapshot"
      type="warning"
      title="先完成一次采集：还没有成功的原始数据，采集配置暂不可用"
      :closable="false"
      data-testid="no-snapshot"
    >
      <el-button link type="primary" @click="router.push('/sources/cmdb/discover')">去发现页采集</el-button>
    </el-alert>

    <el-alert
      v-if="recordsTruncated"
      type="warning"
      title="数据超过读取上限，仅显示部分数据"
      :closable="false"
      data-testid="records-truncated"
    />

    <p class="hint">采集配置只选对象，不选字段。设备的全部字段都在原始层里，用哪些字段到映射配置里选。</p>

    <p v-if="draft.mappingDirty" class="hint" data-testid="mapping-dirty-note">映射有未保存的修改，本列按已保存配置计算</p>

    <el-alert
      v-if="draft.selectionConflict && serverDiff"
      type="error"
      :title="draft.selectionConflict"
      :closable="false"
      data-testid="selection-conflict"
    >
      <p data-testid="server-diff">
        服务端当前勾选 {{ serverDiff.serverIds.length }} 台；服务端多出：{{ serverDiff.added.join('、') || '（无）' }}；草稿多出：{{ serverDiff.removed.join('、') || '（无）' }}。
      </p>
    </el-alert>

    <el-alert v-if="savedMessage" type="success" :title="savedMessage" :closable="false" data-testid="saved-banner">
      <el-button link type="primary" data-testid="go-mapping" @click="goMapping">去映射配置</el-button>
      <el-button link type="primary" data-testid="go-input" @click="goInput">去试算</el-button>
    </el-alert>

    <div class="collect-grid">
      <div class="left">
        <div class="card flush">
          <CatalogTable
          v-if="draft.hasSnapshot"
          :columns="columns"
          :load-all="loadDevices"
          :reload-key="devices.length"
          :total="devices.length"
          :filters="filters"
          :selectable="true"
          :selected-ids="draft.selectionIds"
          :load-error="loadError"
          @selection-change="(ids: number[]) => (selectedIds = ids)"
        />
        </div>
      </div>
      <div class="card right" data-testid="selected-panel">
        <h4>已选设备（{{ draft.selectionIds.length }}）</h4>
        <ul class="selected-list">
          <li v-for="device in selectedDevices" :key="deviceText(device, 'id')">
            {{ deviceText(device, 'id') }} {{ deviceText(device, 'name') }}
            <el-tag size="small" type="info">{{ entityTypeOf(device) }}</el-tag>
            <el-button link size="small" :data-testid="`remove-${deviceText(device, 'id')}`" @click="selectedIds = draft.selectionIds.filter((id) => id !== Number(deviceText(device, 'id')))">移除</el-button>
          </li>
          <li v-for="id in missingDevices" :key="`missing-${id}`" class="missing">
            {{ id }}（不在原始数据里，保存后转换时跳过）
            <el-button link size="small" @click="selectedIds = draft.selectionIds.filter((x) => x !== id)">移除</el-button>
          </li>
        </ul>
        <h4>按实体类型计数</h4>
        <p>{{ selectedSummary }}</p>
        <h4>相关关系（{{ relationStats.total }} 条）</h4>
        <p>两端都在范围内 {{ relationStats.bothIn }} 条；另一端不在范围内 {{ relationStats.otherOut.length }} 条。</p>
        <ul v-if="relationStats.otherOut.length" class="other-out">
          <li v-for="rel in relationStats.otherOut" :key="String(rel['id'])">
            {{ rel['id'] }} {{ rel['relation_type'] }}：{{ deviceName(String(rel['source_device_id'])) }} → {{ deviceName(String(rel['target_device_id'])) }}
          </li>
        </ul>
      </div>
    </div>
  </section>
</template>

<style scoped>
.hint {
  color: var(--muted);
  font-size: 12px;
}
/* 内层两栏网格：类名避开全局壳 .layout（index.css 高度锁定 100vh），防止采集页被强制一屏高。 */
.collect-grid {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(240px, 1fr);
  gap: 16px;
  align-items: start;
}
.selected-list,
.other-out {
  list-style: none;
  margin: 4px 0;
  padding: 0;
  font-size: 13px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.missing {
  color: var(--warning);
}
.right h4 {
  margin: 10px 0 4px;
}
</style>
