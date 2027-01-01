<script setup lang="ts">
import { computed, ref, watch } from 'vue'

/**
 * 目录表格（架构 §2.2 共享组件）：行数据经调用方注入的 loadAll 读取
 * （内部走 GET records 的 limit/cursor 分页），表格本地筛选、分页与行详情。
 * 行详情渲染交给父组件作用域插槽（row-detail）。
 */
export interface CatalogColumn {
  key: string
  label: string
  width?: number
  /** 取值函数：默认按 key 直取。 */
  text?: (row: Record<string, unknown>) => string
}

export interface CatalogFilter {
  key: string
  label: string
  /** keyword = 文本包含匹配（不限字段）；其余为等值匹配。 */
  kind?: 'keyword' | 'equal'
  options?: { label: string; value: string }[]
}

const props = defineProps<{
  columns: CatalogColumn[]
  /** 取全量记录（调用方实现 records 分页循环）。 */
  loadAll: () => Promise<Record<string, unknown>[]>
  total?: number
  filters?: CatalogFilter[]
  pageSize?: number
  selectable?: boolean
  selectedIds?: number[]
  loadError?: string
  /** 变化时重新加载（数据源异步就绪后由调用方递增）。 */
  reloadKey?: number
}>()

const emit = defineEmits<{
  (e: 'row-click', row: Record<string, unknown>): void
  (e: 'selection-change', ids: number[]): void
  (e: 'loaded', rows: Record<string, unknown>[]): void
}>()

const allRows = ref<Record<string, unknown>[]>([])
const loading = ref(false)
const keyword = ref('')
const equalValues = ref<Record<string, string>>({})
const page = ref(1)

const pageSize = props.pageSize ?? 20

async function reload(): Promise<void> {
  loading.value = true
  try {
    allRows.value = await props.loadAll()
    page.value = 1
    emit('loaded', allRows.value)
  } finally {
    loading.value = false
  }
}

watch(() => props.loadAll, () => void reload(), { immediate: true })
watch(() => props.reloadKey, (next, prev) => {
  if (next !== prev) void reload()
})

const filteredRows = computed(() => {
  let rows = allRows.value
  const kw = keyword.value.trim().toLowerCase()
  if (kw) {
    rows = rows.filter((row) => props.columns.some((col) => cellText(row, col).toLowerCase().includes(kw)))
  }
  for (const f of props.filters ?? []) {
    if (f.kind === 'keyword') continue
    const value = equalValues.value[f.key]
    if (!value) continue
    rows = rows.filter((row) => String(row[f.key] ?? '') === value)
  }
  return rows
})

const totalPages = computed(() => Math.max(1, Math.ceil(filteredRows.value.length / pageSize)))
const pageRows = computed(() => filteredRows.value.slice((page.value - 1) * pageSize, page.value * pageSize))

watch(filteredRows, () => {
  if (page.value > totalPages.value) page.value = 1
})

function cellText(row: Record<string, unknown>, col: CatalogColumn): string {
  if (col.text) return col.text(row)
  const value = row[col.key]
  if (value === undefined || value === null) return ''
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

function rowId(row: Record<string, unknown>): number {
  const id = Number(row['id'])
  return Number.isFinite(id) ? id : -1
}

function isSelected(row: Record<string, unknown>): boolean {
  return (props.selectedIds ?? []).includes(rowId(row))
}

function toggleRow(row: Record<string, unknown>, checked: boolean): void {
  const id = rowId(row)
  const current = new Set(props.selectedIds ?? [])
  if (checked) current.add(id)
  else current.delete(id)
  emit('selection-change', [...current])
}

function toggleAll(checked: boolean): void {
  if (!checked) {
    emit('selection-change', [])
    return
  }
  const current = new Set(props.selectedIds ?? [])
  for (const row of pageRows.value) current.add(rowId(row))
  emit('selection-change', [...current])
}

const allPageSelected = computed(() => pageRows.value.length > 0 && pageRows.value.every((row) => isSelected(row)))

defineExpose({ reload, allRows: filteredRows })
</script>

<template>
  <div class="catalog-table" data-testid="catalog-table">
    <div class="toolbar">
      <el-input
        v-for="f in (filters ?? []).filter((f) => f.kind === 'keyword')"
        :key="f.key"
        v-model="keyword"
        :placeholder="f.label"
        clearable
        size="small"
        class="keyword"
        :data-testid="`filter-${f.key}`"
      />
      <el-select
        v-for="f in (filters ?? []).filter((f) => f.kind !== 'keyword')"
        :key="f.key"
        v-model="equalValues[f.key]"
        :placeholder="f.label"
        clearable
        size="small"
        class="filter"
        :data-testid="`filter-${f.key}`"
      >
        <el-option v-for="opt in f.options ?? []" :key="opt.value" :value="opt.value" :label="opt.label" />
      </el-select>
      <span class="spacer" />
      <el-checkbox
        v-if="selectable"
        :model-value="allPageSelected"
        data-testid="select-page-all"
        @change="(checked: boolean | string | number) => toggleAll(Boolean(checked))"
      >选中本页</el-checkbox>
      <span v-if="total !== undefined" class="total" data-testid="catalog-total">共 {{ total }} 条</span>
    </div>
    <div v-if="loadError" class="load-error" data-testid="catalog-error">{{ loadError }}</div>
    <el-table
      v-else
      :data="pageRows"
      size="small"
      v-loading="loading"
      @row-click="(row: Record<string, unknown>) => emit('row-click', row)"
    >
      <el-table-column v-if="selectable" width="42">
        <template #header>
          <el-checkbox :model-value="allPageSelected" @change="(checked: boolean | string | number) => toggleAll(Boolean(checked))" />
        </template>
        <template #default="{ row }">
          <el-checkbox
            :model-value="isSelected(row)"
            :data-testid="`select-${rowId(row)}`"
            @click.stop
            @change="(checked: boolean | string | number) => toggleRow(row, Boolean(checked))"
          />
        </template>
      </el-table-column>
      <el-table-column v-for="col in columns" :key="col.key" :label="col.label" :width="col.width" :prop="col.key">
        <template #default="{ row }">{{ cellText(row, col) }}</template>
      </el-table-column>
    </el-table>
    <div class="pager">
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="filteredRows.length"
        layout="prev, pager, next"
        small
      />
      <span class="page-info">本页 {{ pageRows.length }} 条 / 共 {{ filteredRows.length }} 条</span>
    </div>
    <slot name="row-detail" :rows="pageRows" />
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 8px;
}
.keyword {
  width: 200px;
}
.filter {
  width: 140px;
}
.spacer {
  flex: 1;
}
.total {
  color: #909399;
  font-size: 12px;
}
.load-error {
  color: #f56c6c;
  font-size: 13px;
  padding: 12px 0;
}
.pager {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 8px;
}
.page-info {
  color: #909399;
  font-size: 12px;
}
</style>
