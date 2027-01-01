<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, client } from '@/api/client'
import { describeError, describeMappingConflict } from '@/api/errors'
import { parseModel, type RecordsPageDTO, type VersionDTO, type ValueRuleDTO, type PreviewDTO } from '@/api/types'
import { useSourceDraftStore } from '@/stores/sourceDraft'
import { getSourceInteractions } from './source-interactions'
import RuleEditor from '@/components/RuleEditor.vue'

/**
 * 映射配置页（cmdb-ui.md 第 4 节）：实体映射、字段映射、关系映射、转换预览四页签
 * 一起保存；保存同时发送 If-Match + If-Model-Match + If-Snapshot-Match；
 * 428/412（模型/快照细分）/503 分别呈现且草稿保留；模型离线（cached）禁止保存。
 */
const SOURCE = 'cmdb'
/** records 读取上限页数（50 页 × 100 条，契约禁止静默截断，触顶显示警示）。 */
const MAX_RECORD_PAGES = 50
const router = useRouter()
const draft = useSourceDraftStore()
const notify = () => getSourceInteractions()

const activeTab = ref('entities')
const saving = ref(false)
const savedMessage = ref('')
const mappingSavedAt = ref('')
const devices = ref<Record<string, unknown>[]>([])
const relations = ref<Record<string, unknown>[]>([])
const relationTypes = ref<Record<string, unknown>[]>([])
const commonFieldNames = ref<string[]>([])
const loading = ref(false)
const recordsTruncated = ref(false)

const ROOT_FIELDS = ['id', 'cmdb_id', 'name', 'status', 'model_id', 'model_name', 'model_category']
const PROGRAM_FIELDS = ['id', 'environment', 'source', 'observed_sources']
const LOCKED_REQUIRED = ['app_code', 'service_key']

const model = computed(() => parseModel(draft.model))

const deviceText = (row: Record<string, unknown>, key: string): string => {
  const value = row[key]
  return value === undefined || value === null ? '' : String(value)
}

// ---------- 头部信息 ----------
const observedAtText = computed(() => (draft.observedAt ? new Date(draft.observedAt).toLocaleString() : '—'))
const savedAtText = computed(() => (mappingSavedAt.value ? new Date(mappingSavedAt.value).toLocaleString() : '未保存过'))
const selectedCount = computed(() => draft.savedSelectionIds.length || draft.selectionIds.length)
const modelLabel = computed(() => (draft.model ? `${draft.workspace}/${draft.environment}` : '—'))
const modelOffline = computed(() => draft.model?.cached === true)
const modelReadAtText = computed(() => (draft.model?.read_at ? new Date(draft.model.read_at).toLocaleString() : '—'))

// ---------- 实体映射 ----------
interface EntityRow {
  record: string
  modelName: string
  devices: Record<string, unknown>[]
  totalInCmdb: number
}

/** 采集范围内设备涉及的模型行 + 「其余设备模型」默认行。 */
const entityRows = computed<EntityRow[]>(() => {
  const rows: EntityRow[] = []
  const byModel = new Map<string, Record<string, unknown>[]>()
  for (const device of devices.value) {
    const modelId = deviceText(device, 'model_id')
    const list = byModel.get(modelId) ?? []
    list.push(device)
    byModel.set(modelId, list)
  }
  const chosen = new Set(draft.savedSelectionIds.length > 0 ? draft.savedSelectionIds : draft.selectionIds)
  for (const [modelId, list] of byModel) {
    const selected = list.filter((d) => chosen.has(Number(deviceText(d, 'id'))))
    if (selected.length === 0) continue
    rows.push({
      record: modelId,
      modelName: deviceText(list[0] ?? {}, 'model_name'),
      devices: selected,
      totalInCmdb: list.length,
    })
  }
  rows.sort((a, b) => Number(a.record) - Number(b.record))
  return rows
})

function entityTypeOfRecord(record: string): string {
  const entry = draft.mapping?.entities?.find((e) => e.record === record)
  return entry?.entityType ?? ''
}

function setEntityType(record: string, entityType: string): void {
  const m = draft.mapping
  if (!m) return
  const entries = m.entities ?? []
  const existing = entries.find((e) => e.record === record)
  if (existing) existing.entityType = entityType
  else entries.push({ record, entityType })
  m.entities = entries
}

function defaultEntityType(): string {
  return entityTypeOfRecord('*')
}

const entitySummary = computed(() => {
  const counts: Record<string, number> = {}
  for (const device of devices.value) {
    const type = entityTypeOfDevice(device)
    counts[type] = (counts[type] ?? 0) + 1
  }
  const parts = Object.entries(counts).filter(([t]) => t !== '').map(([t, n]) => `${t} ${n}`)
  return `采集范围内 ${devices.value.length} 台设备，涉及 ${entityRows.value.length} 个模型${parts.length > 0 ? `：${parts.join('、')}` : ''}`
})

/** 设备 → 实体类型：按模型条目，缺省按默认行。 */
function entityTypeOfDevice(device: Record<string, unknown>): string {
  const modelId = deviceText(device, 'model_id')
  const entry = draft.mapping?.entities?.find((e) => e.record === modelId)
  if (entry) return entry.entityType
  return defaultEntityType()
}

/** CMDB 设备能产生的实体集（关系映射端点置灰依据，含服务与默认行）。 */
const deviceProducibleTypes = computed(() => {
  const types = new Set<string>()
  for (const entry of draft.mapping?.entities ?? []) {
    if (entry.entityType) types.add(entry.entityType)
  }
  types.add('service')
  return [...types]
})

const entityOptions = computed(() => [
  { value: '', label: '不转换' },
  ...model.value.entitySets.map((es) => ({ value: es.short, label: `${es.label} ${es.name}` })),
])

// ---------- 字段映射 ----------
const PROGRAM_FIELD_NOTE = '由程序生成，不在此映射'

/** 字段映射页签：映射里出现的实体类型（含 keys/fields 引用），默认 aiops 为应用/服务/资源。 */
const fieldTypeTabs = computed(() => {
  const names = new Set<string>()
  for (const entry of draft.mapping?.entities ?? []) {
    if (entry.entityType) names.add(entry.entityType)
  }
  for (const key of Object.keys(draft.mapping?.keys ?? {})) names.add(key)
  for (const key of Object.keys(draft.mapping?.fields ?? {})) names.add(key)
  return [...names].filter((n) => n !== '')
})

const activeFieldType = ref('')

interface FieldRow {
  name: string
  label: string
  type: string
  inModel: boolean
  rule: ValueRuleDTO | null
}

const fieldRowsForActive = computed(() => {
  const type = activeFieldType.value || fieldTypeTabs.value[0] || ''
  if (!type) return []
  const entitySet = model.value.entitySets.find((es) => es.short === type)
  const rules = draft.mapping?.fields?.[type] ?? []
  const rows: FieldRow[] = []
  for (const field of entitySet?.fields ?? []) {
    if (PROGRAM_FIELDS.includes(field.name)) continue
    rows.push({
      name: field.name,
      label: field.label,
      type: field.type,
      inModel: true,
      rule: rules.find((r) => r.name === field.name) ?? null,
    })
  }
  // 映射里配了、模型里没有的字段：显示并标记（校验时报错）。
  for (const rule of rules) {
    if (!rule.name) continue
    if ((entitySet?.fields ?? []).some((f) => f.name === rule.name)) continue
    if (PROGRAM_FIELDS.includes(rule.name)) continue
    rows.push({ name: rule.name, label: rule.name, type: '—', inModel: false, rule })
  }
  return rows
})

function requiredLocked(name: string): boolean {
  return LOCKED_REQUIRED.includes(name)
}

function isRequired(row: FieldRow): boolean {
  return row.rule?.required === true
}

function setRequired(row: FieldRow, value: boolean): void {
  upsertRule(row.name, (r) => {
    r.required = value
  })
}

function setPaths(row: FieldRow, paths: string[]): void {
  upsertRule(row.name, (r) => {
    r.mode = 'paths'
    r.paths = paths
  })
}

function upsertRule(name: string, mutate: (rule: ValueRuleDTO) => void): void {
  const m = draft.mapping
  if (!m) return
  const fields = m.fields ?? {}
  const type = activeFieldType.value
  const rules = fields[type] ?? []
  let rule = rules.find((r) => r.name === name)
  if (!rule) {
    rule = { name, mode: 'paths', paths: [] } as ValueRuleDTO
    rules.push(rule)
  }
  mutate(rule)
  fields[type] = rules
  m.fields = fields
}

/** 取值情况：按该类型设备在候选路径上取值（前端按已加载记录实时计算）。 */
function coverageOf(row: FieldRow): { text: string; sample: string } {
  const type = activeFieldType.value
  const paths = row.rule?.paths ?? []
  const devicesOfType = devices.value.filter((d) => entityTypeOfDevice(d) === type)
  if (paths.length === 0 || paths.every((p) => p === '')) return { text: '没有配候选路径，同步后是空的', sample: '' }
  let withValue = 0
  let sample = ''
  for (const device of devicesOfType) {
    const value = firstPathValue(device, paths)
    if (value !== undefined && String(value) !== '') {
      withValue += 1
      if (!sample) sample = String(value)
    }
  }
  return { text: `${devicesOfType.length} 台中 ${withValue} 台有值`, sample }
}

function firstPathValue(device: Record<string, unknown>, paths: string[]): unknown {
  for (const path of paths) {
    const value = getPath(device, path)
    if (value !== undefined && value !== null && String(value) !== '') return value
  }
  return undefined
}

function getPath(device: Record<string, unknown>, path: string): unknown {
  if (path.startsWith('field_values.')) {
    const fv = (device['field_values'] ?? {}) as Record<string, unknown>
    return fv[path.slice('field_values.'.length)]
  }
  return device[path]
}

/** 状态列：正常 / 部分设备没有这个字段 / 没配候选路径。 */
function fieldStatus(row: FieldRow): { text: string; tone: 'ok' | 'warn' } {
  const paths = (row.rule?.paths ?? []).filter((p) => p !== '')
  if (paths.length === 0) return { text: '没有配候选路径，同步后是空的', tone: 'warn' }
  const devicesOfType = devices.value.filter((d) => entityTypeOfDevice(d) === activeFieldType.value)
  const missing = devicesOfType.filter((device) => !deviceHasField(device, paths))
  if (missing.length > 0) return { text: '部分设备没有这个字段', tone: 'warn' }
  return { text: '正常', tone: 'ok' }
}

function deviceHasField(device: Record<string, unknown>, paths: string[]): boolean {
  return paths.some((path) => pathExists(device, path))
}

function pathExists(device: Record<string, unknown>, path: string): boolean {
  if (path.startsWith('field_values.')) {
    const name = path.slice('field_values.'.length)
    const fv = (device['field_values'] ?? {}) as Record<string, unknown>
    if (name in fv) return true
    return commonFieldNames.value.includes(name)
  }
  return ROOT_FIELDS.includes(path)
}

const catalogOptions = computed(() => (draft.snapshot?.catalog?.items ?? []).map((c) => c.name))

function modelFullName(type: string): string {
  const found = model.value.entitySets.find((es) => es.short === type)
  return found ? found.name : type
}

// ---------- 业务键（keys） ----------
function keyRule(type: string): ValueRuleDTO | null {
  return draft.mapping?.keys?.[type] ?? null
}

function setKeyPaths(type: string, paths: string[]): void {
  const m = draft.mapping
  if (!m) return
  const keys = m.keys ?? {}
  const rule = keys[type] ?? ({ mode: 'paths', paths: [] } as ValueRuleDTO)
  rule.mode = 'paths'
  rule.paths = paths
  keys[type] = rule
  m.keys = keys
}

function setKeyTemplate(type: string, template: string): void {
  const m = draft.mapping
  if (!m) return
  const keys = m.keys ?? {}
  const rule = keys[type] ?? ({ mode: 'template', template: '' } as ValueRuleDTO)
  rule.mode = 'template'
  rule.template = template
  keys[type] = rule
  m.keys = keys
}

// ---------- 关系映射 ----------
const RELATION_ATTR = 'evidence_url'

interface RelationRow {
  code: string
  name: string
  isActive: boolean
  count: number
  type: string
  endpoints: string
}

const relationRows = computed<RelationRow[]>(() => {
  const counts: Record<string, number> = {}
  for (const rel of relations.value) {
    const type = String(rel['relation_type'] ?? '')
    counts[type] = (counts[type] ?? 0) + 1
  }
  return relationTypes.value.map((rt) => {
    const code = String(rt['code'] ?? '')
    const entry = draft.mapping?.relations?.find((r) => r.from === code)
    const pairs = model.value.links.filter((l) => l.type === code)
    return {
      code,
      name: String(rt['name'] ?? ''),
      isActive: rt['is_active'] === true,
      count: counts[code] ?? 0,
      type: entry?.type ?? '',
      endpoints: pairs.map((p) => `${p.src} → ${p.dst}`).join('；'),
    }
  })
})

function shortOf(name: string): string {
  return name.startsWith('aiops.') ? name.slice('aiops.'.length) : name
}

function relationTypeOptions(row: RelationRow): { value: string; label: string; disabled: boolean }[] {
  const types = [...new Set(model.value.links.map((l) => l.type))]
  return [
    { value: '', label: '不映射', disabled: false },
    ...types.map((t) => ({
      value: t,
      label: t,
      disabled: !model.value.links.some(
        (l) => l.type === t && deviceProducibleTypes.value.includes(shortOf(l.src)) && deviceProducibleTypes.value.includes(shortOf(l.dst)),
      ),
    })),
  ].map((opt) => (opt.value === row.type ? { ...opt, disabled: false } : opt))
}

function setRelationType(code: string, type: string): void {
  const m = draft.mapping
  if (!m) return
  const relations = m.relations ?? []
  const existing = relations.find((r) => r.from === code)
  if (existing) existing.type = type
  else relations.push({ from: code, type, attrs: evidenceAttrs() })
  m.relations = relations
}

function evidenceAttrs(): Record<string, ValueRuleDTO> {
  return { [RELATION_ATTR]: { mode: 'template', template: evidenceTemplate.value } }
}

const EVIDENCE_PLACEHOLDERS = ['{url}', '{source_device_id}', '{target_device_id}', '{relation_id}']

const evidenceTemplate = ref('{url}/devices/{source_device_id}')

const evidencePreview = computed(() => {
  const sample = relations.value[0]
  if (!sample) return evidenceTemplate.value
  return evidenceTemplate.value
    .replaceAll('{url}', draft.connection?.url ?? '')
    .replaceAll('{source_device_id}', String(sample['source_device_id'] ?? ''))
    .replaceAll('{target_device_id}', String(sample['target_device_id'] ?? ''))
    .replaceAll('{relation_id}', String(sample['id'] ?? ''))
})

function applyEvidenceTemplate(): void {
  const m = draft.mapping
  if (!m) return
  for (const entry of m.relations ?? []) {
    if (entry.type === '') continue
    entry.attrs = { ...(entry.attrs ?? {}), [RELATION_ATTR]: { mode: 'template', template: evidenceTemplate.value } }
  }
}

const invalidPlaceholders = computed(() =>
  [...evidenceTemplate.value.matchAll(/\{(\w+)\}/g)]
    .map((match) => match[0])
    .filter((ph) => !EVIDENCE_PLACEHOLDERS.includes(ph)),
)

// ---------- 校验与保存（cmdb-ui.md 4.5） ----------
const validationErrors = ref<string[]>([])
const validationWarnings = ref<string[]>([])

function validate(): { errors: string[]; warnings: string[] } {
  const errors: string[] = []
  const warnings: string[] = []
  const m = draft.mapping
  if (!m) return { errors: ['映射配置未加载'], warnings }
  const modelShorts = new Set(model.value.entitySets.map((es) => es.short))
  const modelTypes = new Set(model.value.links.map((l) => l.type))
  const producible = deviceProducibleTypes.value

  for (const entry of m.entities ?? []) {
    if (entry.entityType && !modelShorts.has(entry.entityType)) {
      errors.push(`实体映射：实体类型 ${entry.entityType} 不在当前模型里`)
    }
  }
  if ((m.entities ?? []).some((e) => e.entityType === 'service') && entityTypeCounts.value['service'] === undefined) {
    warnings.push('实体映射：设为服务的模型下没有被勾选的设备')
  }

  for (const [type, rules] of Object.entries(m.fields ?? {})) {
    if (!modelShorts.has(type)) continue
    const devicesOfType = devices.value.filter((d) => entityTypeOfDevice(d) === type)
    for (const rule of rules) {
      if (!rule.name) continue
      const inModel = (model.value.entitySets.find((es) => es.short === type)?.fields ?? []).some((f) => f.name === rule.name)
      if (!inModel) {
        errors.push(`字段映射：目标字段 ${type}.${rule.name} 不在当前模型里`)
        continue
      }
      const paths = (rule.paths ?? []).filter((p) => p !== '')
      if (paths.length === 0) {
        if (rule.required) errors.push(`字段映射：必填字段 ${type}.${rule.name} 没有配候选路径`)
        else warnings.push(`字段映射：${type}.${rule.name} 没有配候选路径，同步后是空的`)
        continue
      }
      for (const path of paths) {
        if (path.startsWith('field_values.')) {
          const name = path.slice('field_values.'.length)
          const known =
            commonFieldNames.value.includes(name) ||
            devicesOfType.some((d) => name in ((d['field_values'] ?? {}) as Record<string, unknown>))
          if (!known) {
            warnings.push(`字段映射：候选路径 ${path} 里，${name} 不在设备模型的字段或通用字段里（自定义字段要写成 field_values.${name} 之外的根字段不带前缀）`)
          }
        } else if (!ROOT_FIELDS.includes(path)) {
          warnings.push(`字段映射：候选路径 ${path} 的写法不对：${path} 不是设备的根字段；根字段不带前缀（如 id、name、status）`)
        }
      }
      if (rule.required) {
        const missing = devicesOfType.filter((d) => {
          const value = firstPathValue(d, paths)
          return value === undefined || String(value) === ''
        })
        for (const device of missing) {
          errors.push(`设备 ${deviceText(device, 'id')}（${deviceText(device, 'model_name')}）的「${rule.name}」没有值，它是必填字段，本轮不合成、不写入`)
        }
      } else {
        const noField = devicesOfType.filter((d) => !deviceHasField(d, paths))
        for (const device of noField.slice(0, 5)) {
          warnings.push(`设备 ${deviceText(device, 'id')}（${deviceText(device, 'model_name')}）在 CMDB 里没有「${rule.name}」对应的字段，同步后会是空的`)
        }
      }
    }
  }

  for (const entry of m.relations ?? []) {
    if (entry.type && !modelTypes.has(entry.type)) {
      errors.push(`关系映射：关系元素 ${entry.type} 不在当前模型里`)
      continue
    }
    if (entry.type) {
      const pairs = model.value.links.filter((l) => l.type === entry.type)
      const legal = pairs.some((p) => producible.includes(shortOf(p.src)) && producible.includes(shortOf(p.dst)))
      if (!legal) errors.push(`关系映射：CMDB 关系类型 ${entry.from} 对应的 ${entry.type} 没有 CMDB 能产生的合法端点组合`)
    }
  }
  for (const ph of invalidPlaceholders.value) {
    errors.push(`关系映射：证据地址模板占位符 ${ph} 不在可用列表里`)
  }
  return { errors, warnings }
}

const entityTypeCounts = computed(() => {
  const counts: Record<string, number> = {}
  for (const device of devices.value) {
    const type = entityTypeOfDevice(device)
    counts[type] = (counts[type] ?? 0) + 1
  }
  return counts
})

function runValidation(): void {
  const result = validate()
  validationErrors.value = result.errors
  validationWarnings.value = result.warnings
  if (result.errors.length > 0) {
    notify().notifyError(`校验发现 ${result.errors.length} 个错误，请先处理`)
  } else if (result.warnings.length > 0) {
    notify().notifyWarning(`校验发现 ${result.warnings.length} 个警告，保存时会要求确认`)
  } else {
    notify().notifySuccess('校验通过，没有错误与警告')
  }
}

async function saveMapping(): Promise<void> {
  const result = validate()
  validationErrors.value = result.errors
  validationWarnings.value = result.warnings
  if (result.errors.length > 0) {
    notify().notifyError(`有 ${result.errors.length} 个错误阻止保存：${result.errors[0]}${result.errors.length > 1 ? ` 等 ${result.errors.length} 项` : ''}`)
    return
  }
  if (result.warnings.length > 0) {
    const ok = await getSourceInteractions().confirmProceed(
      `存在 ${result.warnings.length} 个警告（如字段取不到值、候选路径写法），转换时会报告。确认保存吗？`,
    )
    if (!ok) return
  }
  if (modelOffline.value) {
    notify().notifyError('uModel 读不到模型（当前为缓存副本），不能保存映射')
    return
  }
  const m = draft.mapping
  if (!m || !draft.snapshot) return
  saving.value = true
  try {
    // 三条件头：If-Match（目标修订）+ If-Model-Match（编辑时完整模型指纹）+ If-Snapshot-Match（当前快照 ID）。
    const revision = await client.put<{ revision: number }>(
      `/targets/${draft.targetId}/sources/${SOURCE}/mapping`,
      JSON.parse(JSON.stringify(m)),
      draft.mappingETag || `"${draft.targetRevision}"`,
      {
        'If-Model-Match': draft.model?.fingerprint ?? '',
        'If-Snapshot-Match': draft.snapshot.id,
      },
    )
    draft.markMappingSaved(revision.revision, m)
    savedMessage.value = `已保存（修订 ${revision.revision}）`
    notify().notifySuccess(savedMessage.value)
    await loadSavedAt()
  } catch (err) {
    if (err instanceof ApiError && err.status === 412) {
      draft.mappingConflict = describeMappingConflict(err)
      notify().notifyError(draft.mappingConflict)
      return
    }
    if (err instanceof ApiError && err.status === 428) {
      await reloadConditions()
      notify().notifyError('缺少保存条件（If-Match / If-Model-Match / If-Snapshot-Match），已重新读取最新修订，请再次保存')
      return
    }
    notify().notifyError(describeError(err, '保存映射配置失败'))
  } finally {
    saving.value = false
  }
}

async function reloadConditions(): Promise<void> {
  await Promise.allSettled([draft.loadMapping(), draft.loadModel(), draft.loadSnapshot()])
}

// ---------- 转换预览（POST S/preview，随草稿自动刷新） ----------
const preview = ref<PreviewDTO | null>(null)
const previewLoading = ref(false)
const previewError = ref('')
const selectedPreviewRecord = ref('')
/** cmdb-ui.md 4.4：改实体映射、候选路径、关系映射或证据地址模板，预览立刻跟着变（debounce 800ms）。 */
const PREVIEW_DEBOUNCE_MS = 800

async function runPreview(): Promise<void> {
  const m = draft.mapping
  if (!m || !draft.snapshot) return
  previewLoading.value = true
  previewError.value = ''
  try {
    preview.value = await client.post<PreviewDTO>(`/targets/${draft.targetId}/sources/${SOURCE}/preview`, {
      snapshot_id: draft.snapshot.id,
      selection: { include_device_ids: draft.selectionIds.length > 0 ? draft.selectionIds : draft.savedSelectionIds },
      mapping: JSON.parse(JSON.stringify(m)),
    })
    previewStale.value = false
    if (preview.value && preview.value.examples.length > 0) {
      selectedPreviewRecord.value = preview.value.examples[0]?.record ?? ''
    }
  } catch (err) {
    previewError.value = describeError(err, '转换预览失败')
  } finally {
    previewLoading.value = false
  }
}

/** 草稿指纹：实体/字段/关系映射、证据地址模板、采集勾选任一变化即失效。 */
const draftFingerprint = computed(() =>
  JSON.stringify({ mapping: draft.mapping, selection: draft.selectionIds, saved: draft.savedSelectionIds }),
)
const previewStale = ref(false)
let previewTimer: ReturnType<typeof setTimeout> | null = null

watch(draftFingerprint, (next, prev) => {
  if (next === prev || !draft.snapshot || !draft.mapping) return
  // 尚未生成过预览且不在预览页签：只标脏，首次进入预览页签时立即刷新（避免页面加载即发请求）。
  if (activeTab.value !== 'preview' && !preview.value) {
    previewStale.value = true
    return
  }
  if (previewTimer) clearTimeout(previewTimer)
  previewTimer = setTimeout(() => {
    previewTimer = null
    void runPreview()
  }, PREVIEW_DEBOUNCE_MS)
})

onScopeDispose(() => {
  if (previewTimer) clearTimeout(previewTimer)
})

const previewDevices = computed(() =>
  devices.value
    .filter((d) => draft.selectionIds.includes(Number(deviceText(d, 'id'))))
    .map((d) => ({
      id: deviceText(d, 'id'),
      name: deviceText(d, 'name'),
      model: deviceText(d, 'model_name'),
      type: entityTypeOfDevice(d),
    })),
)

// ---------- 左列筛选（cmdb-ui.md 4.4：按关键词与实体类型） ----------
const previewKeyword = ref('')
const previewType = ref('')
const PREVIEW_PAGE_SIZE = 20
const previewPage = ref(1)

const previewTypeOptions = computed(() => [
  ...new Set(previewDevices.value.map((d) => d.type).filter((t) => t !== '')),
])

const previewDevicesFiltered = computed(() => {
  const kw = previewKeyword.value.trim().toLowerCase()
  const type = previewType.value
  return previewDevices.value.filter((d) => {
    if (type && d.type !== type) return false
    if (!kw) return true
    return `${d.id} ${d.name} ${d.model}`.toLowerCase().includes(kw)
  })
})

const previewPageRows = computed(() =>
  previewDevicesFiltered.value.slice((previewPage.value - 1) * PREVIEW_PAGE_SIZE, previewPage.value * PREVIEW_PAGE_SIZE),
)

watch([previewKeyword, previewType], () => {
  previewPage.value = 1
})

/** 实体候选按实体类型拆分（顶部汇总括号）。 */
const previewEntityBreakdown = computed(() => {
  const counts: Record<string, number> = {}
  for (const d of previewDevices.value) counts[d.type || '不转换'] = (counts[d.type || '不转换'] ?? 0) + 1
  return Object.entries(counts)
    .map(([t, n]) => `${t} ${n}`)
    .join('、')
})

/**
 * 关系候选（cmdb-ui.md 4.4 顶部汇总）：按当前草稿在客户端逐对计算，口径对齐后端
 * convert.go convertRelations 跳过规则——关系类型已映射；两端设备都在采集勾选范围内
 * 且都参与转换（「不转换」端点不产生实体候选，关系随之跳过）；该设备对的实体类型组合
 * 是模型里该关系类型的合法端点（isLegalPair 语义，逐对校验而非仅类型级合法）。零后端变更。
 */
const relationCandidateCount = computed(() => {
  const mapped = new Map((draft.mapping?.relations ?? []).filter((r) => r.type !== '').map((r) => [r.from, r.type]))
  const chosen = new Set(draft.selectionIds.length > 0 ? draft.selectionIds : draft.savedSelectionIds)
  const kindOfDevice = new Map<number, string>()
  for (const device of devices.value) kindOfDevice.set(Number(deviceText(device, 'id')), entityTypeOfDevice(device))
  let n = 0
  for (const rel of relations.value) {
    const type = mapped.get(String(rel['relation_type'] ?? ''))
    if (!type) continue
    const src = Number(rel['source_device_id'])
    const dst = Number(rel['target_device_id'])
    if (!chosen.has(src) || !chosen.has(dst)) continue
    const srcKind = kindOfDevice.get(src)
    const dstKind = kindOfDevice.get(dst)
    // 「不转换」（空类型）或不在已加载记录里的端点不产生实体候选。
    if (!srcKind || !dstKind) continue
    if (!model.value.links.some((l) => l.type === type && shortOf(l.src) === srcKind && shortOf(l.dst) === dstKind)) continue
    n += 1
  }
  return n
})

const selectedExample = computed(() => preview.value?.examples.find((e) => e.record === selectedPreviewRecord.value) ?? null)

function recordIssues(record: string): PreviewDTO['issues'] {
  return (preview.value?.issues ?? []).filter((i) => i.record === record)
}

// ---------- 数据加载 ----------
async function loadSavedAt(): Promise<void> {
  try {
    const data = await client.get<{ items: VersionDTO[] }>(`/targets/${draft.targetId}/versions`, { component: 'mapping', source: SOURCE, limit: 1 })
    mappingSavedAt.value = data.items[0]?.created_at ?? ''
  } catch {
    mappingSavedAt.value = ''
  }
}

/** records 分页循环：limit=100 翻游标直到取完；触到读取上限时置位警示（不再静默截断）。 */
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
  recordsTruncated.value = recordsTruncated.value || truncated
  return items
}

function onTabChange(name: string | number): void {
  // 首次进入转换预览页签（或草稿变过）时立即刷新一次。
  if (name === 'preview' && draft.mapping && draft.snapshot && (!preview.value || previewStale.value)) {
    void runPreview()
  }
}

async function loadRecords(): Promise<void> {
  if (!draft.snapshot) return
  loading.value = true
  recordsTruncated.value = false
  try {
    const [deviceItems, relationItems, typeItems] = await Promise.all([
      fetchAllKind('devices'),
      fetchAllKind('relations'),
      fetchAllKind('relation_types'),
    ])
    devices.value = deviceItems
    relations.value = relationItems
    relationTypes.value = typeItems
    commonFieldNames.value = (draft.snapshot?.catalog?.items ?? [])
      .filter((c) => c.group === 'field_values')
      .map((c) => c.name)
  } catch (err) {
    notify().notifyError(describeError(err, '读取原始数据失败'))
  } finally {
    loading.value = false
  }
}

function onFieldTypeTab(name: string | number): void {
  activeFieldType.value = String(name)
}

function goCollect(): void {
  void router.push('/sources/cmdb/collect')
}

onMounted(async () => {
  await draft.bootstrap()
  await loadSavedAt()
  await loadRecords()
  if (!activeFieldType.value && fieldTypeTabs.value.length > 0) {
    activeFieldType.value = fieldTypeTabs.value[0] ?? ''
  }
})
</script>

<template>
  <section class="mapping-page" data-testid="mapping-page">
    <div class="page-head">
      <h2>CMDB · 整理 · 映射配置</h2>
      <span class="spacer" />
      <el-button data-testid="mapping-validate" @click="runValidation">校验</el-button>
      <el-button type="primary" :loading="saving" :disabled="modelOffline || !draft.hasSnapshot" data-testid="mapping-save" @click="saveMapping">保存</el-button>
    </div>
    <div class="head-line" data-testid="mapping-head">
      基于 {{ observedAtText }} 的数据 · 上次保存 {{ savedAtText }} · 采集范围 {{ selectedCount }} 台 · 模型 {{ modelLabel }}
    </div>

    <el-alert
      v-if="modelOffline"
      type="warning"
      :title="`uModel 读不到模型，显示上次读取的副本（读取时间 ${modelReadAtText}），无法刷新。此时可以查看，不能保存。`"
      :closable="false"
      data-testid="model-offline"
    />
    <el-alert v-if="draft.mappingConflict" type="error" :title="draft.mappingConflict" :closable="false" data-testid="mapping-conflict" />
    <el-alert v-if="savedMessage" type="success" :title="savedMessage" :closable="false" data-testid="mapping-saved" />
    <el-alert
      v-if="!draft.savedSelectionIds.length"
      type="warning"
      title="采集配置里还没有勾选设备，映射配置不可用"
      :closable="false"
      data-testid="no-selection"
    >
      <el-button link type="primary" @click="goCollect">去采集配置</el-button>
    </el-alert>

    <el-alert
      v-if="validationErrors.length"
      type="error"
      :title="`校验错误（${validationErrors.length}），阻止保存`"
      :closable="false"
      data-testid="validation-errors"
    >
      <div v-for="(e, i) in validationErrors" :key="i">{{ e }}</div>
    </el-alert>

    <el-alert
      v-if="recordsTruncated"
      type="warning"
      title="数据超过读取上限，仅显示部分数据"
      :closable="false"
      data-testid="records-truncated"
    />

    <el-tabs v-model="activeTab" @tab-change="onTabChange">
      <!-- 实体映射 -->
      <el-tab-pane label="实体映射" name="entities">
        <p class="hint">这里不选同步范围，只决定被勾选的设备变成哪类实体。同步范围在采集配置里选。选项是当前模型的实体集。</p>
        <p data-testid="entity-summary">{{ entitySummary }}</p>
        <el-table :data="entityRows" size="small" data-testid="entity-table">
          <el-table-column label="设备模型" width="220">
            <template #default="{ row }">{{ row.record }} {{ row.modelName }}</template>
          </el-table-column>
          <el-table-column label="勾选的设备">
            <template #default="{ row }">
              {{ row.devices.map((d: Record<string, unknown>) => `${deviceText(d, 'id')} ${deviceText(d, 'name')}`).join('、') }}
            </template>
          </el-table-column>
          <el-table-column label="台数" width="80">
            <template #default="{ row }">{{ row.devices.length }}</template>
          </el-table-column>
          <el-table-column label="实体类型" width="280">
            <template #default="{ row }">
              <el-select
                :model-value="entityTypeOfRecord(row.record)"
                :data-testid="`entity-type-${row.record}`"
                size="small"
                @update:model-value="(value: string) => setEntityType(row.record, value)"
              >
                <el-option v-for="opt in entityOptions" :key="opt.value" :value="opt.value" :label="opt.label" />
              </el-select>
              <div class="muted">
                {{ entityTypeOfRecord(row.record) ? '' : '没有指定，按默认行处理' }}
                <template v-if="row.totalInCmdb > row.devices.length">；共 {{ row.totalInCmdb }} 台，勾选了 {{ row.devices.length }} 台</template>
              </div>
            </template>
          </el-table-column>
        </el-table>
        <div class="default-row" data-testid="entity-default-row">
          <span class="default-label">其余设备模型（默认）</span>
          <el-select
            :model-value="defaultEntityType()"
            data-testid="entity-type-default"
            size="small"
            @update:model-value="(value: string) => setEntityType('*', value)"
          >
            <el-option v-for="opt in entityOptions" :key="opt.value" :value="opt.value" :label="opt.label" />
          </el-select>
          <span class="muted">{{ defaultEntityType() ? `默认 ${modelFullName(defaultEntityType())}` : '默认不转换' }}</span>
        </div>
        <p class="hint">归为服务的设备要有业务键，它在「字段映射 → 服务」里按业务键规则的候选路径取值，取不到就报错、本轮不合成、不写入。</p>
      </el-tab-pane>

      <!-- 字段映射 -->
      <el-tab-pane label="字段映射" name="fields">
        <el-tabs v-model="activeFieldType" @tab-change="onFieldTypeTab">
          <el-tab-pane
            v-for="type in fieldTypeTabs"
            :key="type"
            :name="type"
            :label="`${type === 'application' ? '应用' : type === 'service' ? '服务' : type === 'resource' ? '资源' : type} ${modelFullName(type)}`"
          />
        </el-tabs>
        <el-table :data="fieldRowsForActive" size="small" data-testid="field-table">
          <el-table-column label="模型字段" width="200">
            <template #default="{ row }">
              {{ row.name }}
              <div class="muted">{{ row.label }} · {{ row.type }}</div>
              <div v-if="!row.inModel" class="error-text">不在当前模型里，校验时报错</div>
            </template>
          </el-table-column>
          <el-table-column label="必填" width="110">
            <template #default="{ row }">
              <el-switch
                :model-value="isRequired(row)"
                :disabled="requiredLocked(row.name)"
                :data-testid="`required-${row.name}`"
                @update:model-value="(value: boolean | string | number) => setRequired(row, Boolean(value))"
              />
              <div v-if="requiredLocked(row.name)" class="muted">固定为开</div>
            </template>
          </el-table-column>
          <el-table-column label="候选路径（有序，取第一个有值的）" min-width="280">
            <template #default="{ row }">
              <RuleEditor
                :model-value="(row.rule?.paths ?? []) as string[]"
                :options="catalogOptions"
                :name="`${activeFieldType}-${row.name}`"
                :data-testid="`paths-${row.name}`"
                @update:model-value="(paths: string[]) => setPaths(row, paths)"
              />
            </template>
          </el-table-column>
          <el-table-column label="取值情况" width="180">
            <template #default="{ row }">
              <span v-if="row.name !== 'service_key'" :data-testid="`coverage-${row.name}`">{{ coverageOf(row).text }}</span>
              <span v-else class="muted">按归为服务的设备算（当前 0 台）</span>
              <div v-if="coverageOf(row).sample" class="muted">示例：{{ coverageOf(row).sample }}</div>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="200">
            <template #default="{ row }">
              <span :class="fieldStatus(row).tone === 'warn' ? 'warn-text' : ''" :data-testid="`status-${row.name}`">
                {{ fieldStatus(row).text }}
              </span>
            </template>
          </el-table-column>
        </el-table>
        <p class="muted">{{ PROGRAM_FIELD_NOTE }}的字段（id、environment、source、observed_sources）不列在这里。</p>

        <h4>业务键（决定实体 ID）</h4>
        <div v-for="type in fieldTypeTabs" :key="`key-${type}`" class="key-row">
          <span class="key-name">{{ type }} {{ modelFullName(type) }}</span>
          <el-input
            v-if="keyRule(type)?.mode === 'template'"
            :model-value="String(keyRule(type)?.template ?? '')"
            size="small"
            class="key-template"
            :data-testid="`key-template-${type}`"
            @update:model-value="(value: string) => setKeyTemplate(type, value)"
          />
          <RuleEditor
            v-else-if="keyRule(type)?.mode === 'paths'"
            :model-value="(keyRule(type)?.paths ?? []) as string[]"
            :options="catalogOptions"
            :name="`key-${type}`"
            @update:model-value="(paths: string[]) => setKeyPaths(type, paths)"
          />
          <span v-else class="muted">无业务键规则</span>
        </div>
        <p class="hint">取不到值的可选文本字段写空字符串，必填字段除外；目标字段是文本的，取到的值转成文本。业务键模板里的 id 是设备的数字 id。</p>
      </el-tab-pane>

      <!-- 关系映射 -->
      <el-tab-pane label="关系映射" name="relations">
        <el-table :data="relationRows" size="small" data-testid="relation-table">
          <el-table-column prop="code" label="CMDB 关系类型" width="120" />
          <el-table-column prop="name" label="名称" width="120" />
          <el-table-column label="启用" width="70">
            <template #default="{ row }">{{ row.isActive ? '是' : '否' }}</template>
          </el-table-column>
          <el-table-column prop="count" label="关系数" width="80" />
          <el-table-column label="UModel 关系类型" width="180">
            <template #default="{ row }">
              <el-select
                :model-value="row.type"
                :data-testid="`relation-type-${row.code}`"
                size="small"
                @update:model-value="(value: string) => setRelationType(row.code, value)"
              >
                <el-option v-for="opt in relationTypeOptions(row)" :key="opt.value" :value="opt.value" :label="opt.label" :disabled="opt.disabled" />
              </el-select>
            </template>
          </el-table-column>
          <el-table-column label="合法的起点和终点" min-width="240">
            <template #default="{ row }">{{ row.endpoints || '—' }}</template>
          </el-table-column>
        </el-table>
        <div class="evidence">
          <h4>证据地址模板（对所有配置了证据地址的关系映射一起生效）</h4>
          <el-input v-model="evidenceTemplate" size="small" class="evidence-input" data-testid="evidence-template" @change="applyEvidenceTemplate" />
          <p class="muted">实时预览：<span data-testid="evidence-preview">{{ evidencePreview }}</span></p>
          <p class="muted">
            可用占位符：{url} 是 CMDB 地址，{source_device_id}、{target_device_id}、{relation_id} 取自关系记录。
            <span v-if="invalidPlaceholders.length" class="error-text">不在列表里的占位符：{{ invalidPlaceholders.join('、') }}</span>
          </p>
        </div>
        <p class="hint">下拉选项是当前模型的关系类型；端点组合 CMDB 产生不了的类型显示为不可选。没有映射或端点组合不合法的关系，转换时跳过并在试算里报告。</p>
      </el-tab-pane>

      <!-- 转换预览 -->
      <el-tab-pane label="转换预览" name="preview">
        <div class="preview-head">
          <el-button type="primary" size="small" :loading="previewLoading" data-testid="preview-run" @click="runPreview">按当前草稿预览</el-button>
          <span class="muted" data-testid="preview-counts">
            实体候选 {{ previewDevices.length }}<template v-if="previewEntityBreakdown">（{{ previewEntityBreakdown }}）</template>
            · 关系候选 {{ relationCandidateCount }}
            <template v-if="preview"> · 跳过 {{ preview.counts['skipped'] ?? 0 }} · 警告 {{ preview.counts['warnings'] ?? 0 }}</template>
          </span>
        </div>
        <el-alert v-if="previewError" type="error" :title="previewError" :closable="false" />
        <div class="preview-layout">
          <div class="preview-left">
            <h4>进入转换的原始记录（{{ previewDevices.length }}）</h4>
            <div class="preview-filters">
              <el-input v-model="previewKeyword" size="small" placeholder="关键词（id、名称、模型）" clearable data-testid="preview-keyword" />
              <el-select v-model="previewType" size="small" placeholder="实体类型" clearable data-testid="preview-type">
                <el-option v-for="t in previewTypeOptions" :key="t" :value="t" :label="t" />
              </el-select>
            </div>
            <ul class="preview-list" data-testid="preview-list">
              <li
                v-for="d in previewPageRows"
                :key="d.id"
                :class="{ active: selectedPreviewRecord === `device:${d.id}` }"
                :data-testid="`preview-item-${d.id}`"
                @click="selectedPreviewRecord = `device:${d.id}`"
              >
                <el-tag size="small">{{ d.type || '不转换' }}</el-tag>
                {{ d.id }} {{ d.name }} <span class="muted">{{ d.model }}</span>
              </li>
            </ul>
            <el-pagination
              v-if="previewDevicesFiltered.length > PREVIEW_PAGE_SIZE"
              v-model:current-page="previewPage"
              :page-size="PREVIEW_PAGE_SIZE"
              :total="previewDevicesFiltered.length"
              layout="prev, pager, next"
              small
            />
          </div>
          <div class="preview-right" data-testid="preview-detail">
            <template v-if="selectedExample">
              <h4>它变成了什么（{{ selectedExample.record }}）</h4>
              <p>业务键：{{ selectedExample.key }} · 实体类型：{{ selectedExample.kind }}</p>
              <el-table :data="Object.entries(selectedExample.fields).map(([name, value]) => ({ name, value }))" size="small">
                <el-table-column prop="name" label="模型字段" width="160" />
                <el-table-column label="转换后的值">
                  <template #default="{ row }">{{ typeof row.value === 'object' ? JSON.stringify(row.value) : String(row.value ?? '') }}</template>
                </el-table-column>
              </el-table>
              <h4>这条记录的提示</h4>
              <ul v-if="recordIssues(selectedExample.record).length">
                <li v-for="(issue, i) in recordIssues(selectedExample.record)" :key="i" :class="issue.level === 'error' ? 'error-text' : 'warn-text'">
                  {{ issue.message }}
                </li>
              </ul>
              <p v-else class="muted">没有针对这条记录的提示。</p>
            </template>
            <p v-else class="muted">点左边一条记录，看它变成了什么。改实体映射、候选路径、关系映射或证据地址模板后，预览自动跟着刷新（也可点「按当前草稿预览」手动刷新）。</p>
          </div>
        </div>
        <template v-if="preview && preview.issues.length">
          <h4>全部提示与错误（{{ preview.issues.length }}）</h4>
          <el-table :data="preview.issues" size="small" data-testid="preview-issues">
            <el-table-column prop="level" label="级别" width="80" />
            <el-table-column prop="code" label="类型" width="170" />
            <el-table-column prop="record" label="对象" width="140" />
            <el-table-column prop="message" label="说明" />
          </el-table>
        </template>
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
.hint,
.muted {
  color: #909399;
  font-size: 12px;
}
.error-text {
  color: #f56c6c;
}
.warn-text {
  color: #e6a23c;
}
.default-row {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 8px;
  padding: 8px 12px;
  border: 1px dashed #dcdfe6;
  border-radius: 4px;
}
.default-label {
  width: 180px;
  font-size: 13px;
}
.key-row {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 6px;
}
.key-name {
  width: 220px;
  font-size: 13px;
}
.key-template {
  width: 280px;
}
.evidence {
  margin-top: 12px;
}
.evidence-input {
  max-width: 420px;
}
.preview-head {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 8px;
}
.preview-filters {
  display: flex;
  gap: 8px;
  margin: 4px 0;
}
.preview-filters .el-input {
  width: 200px;
}
.preview-filters .el-select {
  width: 140px;
}
.preview-layout {
  display: grid;
  grid-template-columns: minmax(240px, 1fr) minmax(0, 2fr);
  gap: 16px;
}
.preview-list {
  list-style: none;
  margin: 4px 0;
  padding: 0;
  font-size: 13px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.preview-list li {
  padding: 4px 6px;
  cursor: pointer;
  border-radius: 4px;
}
.preview-list li.active {
  background: #ecf5ff;
}
</style>
