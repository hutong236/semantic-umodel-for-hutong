// M2 前端共享 DTO（对齐 docs/development/openapi.yaml 与 internal/api/dto_m2.go）。
// summary.readback 等后端附加字段契约未声明，按 Record<string, unknown> 宽松读取。

/** 来源连接配置（PUT S/connection / GET S/connection；不含明文凭据）。 */
export interface ConnectionDTO {
  url: string
  auth: 'none' | 'basic' | 'login' | 'bearer'
  timeout_seconds: number
  retries: number
  options: Record<string, unknown>
}

/** 测试连接响应（POST S/test，不落库）。 */
export interface CheckDTO {
  ok: boolean
  issues: IssueDTO[]
  latency_ms?: number
  details?: Record<string, unknown>
}

/** 采集配置（cmdb 形态：include_device_ids）。 */
export interface SelectionDTO {
  include_device_ids: number[]
}

/** 实体映射条目：record 为设备模型 id，'*' 为默认行；entityType 空串表示不转换。 */
export interface EntityMappingDTO {
  record: string
  entityType: string
}

/** 关系映射条目。 */
export interface RelationMappingDTO {
  from: string
  type: string
  attrs?: Record<string, ValueRuleDTO>
}

/** 字段取值规则（ValueRule；本页只用 paths / template）。 */
export interface ValueRuleDTO {
  name?: string
  mode: 'paths' | 'key' | 'rawKey' | 'template' | 'derived' | 'const' | 'block'
  required?: boolean
  paths?: string[]
  normalize?: boolean
  template?: string
  default?: unknown
}

/** 映射配置（PUT S/mapping 的四页签内容一起保存）。 */
export interface MappingDTO {
  entities: EntityMappingDTO[]
  keys: Record<string, ValueRuleDTO>
  fields: Record<string, ValueRuleDTO[]>
  relations: RelationMappingDTO[]
  params?: Record<string, unknown>
}

/** 快照（GET S/snapshot）：catalog 为字段目录，meta 含 counts。 */
export interface SnapshotDTO {
  id: string
  source: string
  generation: number
  observed_at: string
  current: boolean
  catalog: { items?: CatalogFieldDTO[] }
  meta: { counts?: Record<string, number>; connection_digest?: string }
}

export interface CatalogFieldDTO {
  name: string
  label: string
  type: string
  group?: string
  models?: number
  devices?: number
}

/** 记录分页（GET S/snapshots/{id}/records?kind=&filter=&limit=&cursor=）。 */
export interface RecordsPageDTO {
  items: Record<string, unknown>[]
  next_cursor?: string
}

/** 查询响应 data 节的真实形状（BUG-6 实测）：行式信封，header 按列声明 kind/domain/name/version/spec。 */
export interface ModelRowEnvelopeDTO {
  header?: unknown[]
  data?: unknown[]
  [key: string]: unknown
}

/** uModel 模型（GET P/model）。document 为查询响应完整副本（elements 提取见 modelElements）。 */
export interface ModelDTO {
  fingerprint: string
  compatibility: string
  read_at: string
  cached: boolean
  document: {
    data?: ModelElementDTO[] | ModelRowEnvelopeDTO
    items?: ModelElementDTO[]
    elements?: ModelElementDTO[]
    result?: ModelElementDTO[]
    [key: string]: unknown
  }
}

export interface ModelElementDTO {
  name: string
  kind: string
  label?: string
  fields?: { name: string; label?: string; type?: string }[]
  src?: string
  dst?: string
  relation_type?: string
  [key: string]: unknown
}

/** 实体集/关系元素的客户端解析（与 internal/model.ParseQueryResponse 同口径）。 */
export interface ParsedModel {
  entitySets: { name: string; short: string; label: string; fields: { name: string; label: string; type: string }[] }[]
  links: { name: string; type: string; src: string; dst: string }[]
}

/** 由模型副本 document 提取元素列表：真实形状 data.data 行式（header 列名定位）优先，
 * data/items/elements/result 旧推断形状兜底（与 internal/model.rowEnvelopeElements/extractElements 同口径）。 */
export function modelElements(model: ModelDTO | null): ModelElementDTO[] {
  const doc = model?.document
  if (!doc) return []
  const rows = rowEnvelopeElements(doc)
  if (rows !== null) return rows
  for (const key of ['data', 'items', 'elements', 'result'] as const) {
    const value = doc[key]
    if (Array.isArray(value)) return value as ModelElementDTO[]
  }
  return []
}

/** 提取真实查询响应（data.data 行式数组）的元素列表：数组行按 header 列名转元素映射，
 * 对象行直接作为元素；无列名或无有效行返回 null，走旧形状兜底。 */
function rowEnvelopeElements(doc: ModelDTO['document']): ModelElementDTO[] | null {
  const envelope = doc['data']
  if (envelope === null || typeof envelope !== 'object' || Array.isArray(envelope)) return null
  const rows = (envelope as ModelRowEnvelopeDTO)['data']
  if (!Array.isArray(rows)) return null
  const header = headerNames((envelope as ModelRowEnvelopeDTO)['header'])
  const out: ModelElementDTO[] = []
  for (const row of rows) {
    if (Array.isArray(row)) {
      if (header.length === 0) continue // 无列名可定位，交由旧形状兜底判定
      const el: Record<string, unknown> = {}
      const width = Math.min(header.length, row.length)
      for (let i = 0; i < width; i++) {
        const col = header[i]
        if (col === '') continue // 无名列：保留位置但跳过命名
        el[col] = row[i]
      }
      out.push(el as ModelElementDTO)
    } else if (row !== null && typeof row === 'object') {
      out.push(row as ModelElementDTO)
    }
  }
  return out.length > 0 ? out : null
}

/** 按位置对齐 header 列名：非字符串项视为无名列（保留位置、置空名），不压缩索引，
 * 避免后续列名映射整体错位；全部无名时视为无 header。 */
function headerNames(header: unknown): string[] {
  if (!Array.isArray(header)) return []
  const names = header.map((item) => (typeof item === 'string' ? item : ''))
  return names.some((name) => name !== '') ? names : []
}

export function parseModel(model: ModelDTO | null): ParsedModel {
  const entitySets: ParsedModel['entitySets'] = []
  const links: ParsedModel['links'] = []
  for (const el of modelElements(model)) {
    const name = typeof el.name === 'string' ? el.name : ''
    if (name === '') continue
    const spec = specOf(el)
    if (el.kind === 'entity_set') {
      const short = name.startsWith('aiops.') ? name.slice('aiops.'.length) : name
      entitySets.push({
        name,
        short,
        label: elementLabel(el, spec) || short,
        fields: specFields(spec),
      })
    } else if (el.kind === 'entity_set_link') {
      // 关系语义与 Go 侧同口径：Type 取 entity_link_type 短类型（contains/affects），
      // Src/Dst 取端点实体集全名（消费方 validate/isLegalPair 按短类型与全名比较）。
      const src = linkEndpoint(spec['src'])
      let dst = linkEndpoint(spec['dest'])
      if (dst === '') dst = linkEndpoint(spec['dst'])
      let type = textOf(spec['entity_link_type'])
      if (type === '') type = textOf(spec['relation_type'])
      if (src === '' || dst === '' || type === '') continue
      links.push({ name, type, src, dst })
    }
  }
  return { entitySets, links }
}

/** 元素定义对象：真实形状在 spec 列里，旧推断形状直接在元素上（与 Go specOf 同口径）。 */
function specOf(el: ModelElementDTO): Record<string, unknown> {
  const spec: unknown = el.spec
  if (spec !== null && typeof spec === 'object' && !Array.isArray(spec)) {
    return spec as Record<string, unknown>
  }
  return el as Record<string, unknown>
}

/** 实体集字段清单：取 spec.fields，跳过无名字段与协议字段（__ 前缀，与 Go 同口径）。 */
function specFields(spec: Record<string, unknown>): ParsedModel['entitySets'][number]['fields'] {
  const fields: ParsedModel['entitySets'][number]['fields'] = []
  const raw = spec['fields']
  if (!Array.isArray(raw)) return fields
  for (const item of raw) {
    if (item === null || typeof item !== 'object' || Array.isArray(item)) continue
    const f = item as Record<string, unknown>
    const name = textOf(f['name'])
    if (name === '' || name.startsWith('__')) continue
    fields.push({ name, label: fieldLabel(f) || name, type: textOf(f['type']) })
  }
  return fields
}

/** 取实体集显示名：旧形状顶层 label；真实形状 spec.label 或 spec.display_name。
 * 字符串与双语对象统一经 displayNameLabel 归一（与 Go elementLabel 同口径）。 */
function elementLabel(el: ModelElementDTO, spec: Record<string, unknown>): string {
  return displayNameLabel(el.label) || displayNameLabel(spec['label']) || displayNameLabel(spec['display_name'])
}

/** 取字段显示名：旧形状 label；真实形状 display_name（与 Go fieldLabel 同口径）。 */
function fieldLabel(f: Record<string, unknown>): string {
  const label = textOf(f['label'])
  if (label !== '') return label
  return displayNameLabel(f['display_name'])
}

/** 解析显示名：字符串直接用；双语对象中文优先、英文兜底（与 Go displayNameLabel 同口径）。 */
function displayNameLabel(value: unknown): string {
  if (typeof value === 'string') return value
  if (value !== null && typeof value === 'object' && !Array.isArray(value)) {
    const t = value as Record<string, unknown>
    const zh = textOf(t['zh_cn'])
    if (zh !== '') return zh
    return textOf(t['en_us'])
  }
  return ''
}

/** 关系端点实体集全名：真实形状是 {domain,kind,name} 对象（取 name），旧形状是全名字符串。 */
function linkEndpoint(v: unknown): string {
  if (typeof v === 'string') return v
  if (v !== null && typeof v === 'object' && !Array.isArray(v)) {
    return textOf((v as Record<string, unknown>)['name'])
  }
  return ''
}

function textOf(v: unknown): string {
  return typeof v === 'string' ? v : ''
}

/** 预览（POST S/preview）。 */
export interface PreviewDTO {
  counts: Record<string, number>
  examples: PreviewExampleDTO[]
  issues: IssueDTO[]
}

export interface PreviewExampleDTO {
  record: string
  kind: string
  key: string
  fields: Record<string, unknown>
}

/** 异步受理（202）。 */
export interface AcceptedDTO {
  run_id: string
  target_id: string
  status: 'queued' | 'running'
}

export interface IssueDTO {
  level: 'error' | 'warning' | 'info' | string
  code: string
  message: string
  source?: string
  path?: string
  record?: string
}

export interface SourceResultDTO {
  source: string
  generation: number
  snapshot_id?: string
  observed_at?: string
  ok?: boolean
  count?: number
  detail?: Record<string, unknown>
}

/** 运行（GET R / GET P/runs）。 */
export interface RunDTO {
  id: string
  target_id: string
  workspace: string
  environment: string
  revision: number
  model_fingerprint?: string
  actor_id?: string
  trigger_type: 'manual' | 'schedule' | 'retry' | string
  kind: 'collection' | 'trial' | 'sync' | 'model_apply' | string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'partial' | 'unknown' | 'skipped' | string
  phase: 'queued' | 'collect' | 'convert' | 'compose' | 'check' | 'write' | 'finish' | string
  write_state: 'none' | 'complete' | 'partial' | 'unknown' | string
  created_at: string
  started_at?: string
  finished_at?: string
  sources?: SourceResultDTO[]
  trial_id?: string
  eligible?: boolean
  error_code?: string
  summary?: RunSummaryDTO
  execution_revision: number
  compatibility?: string
}

/** 运行 summary；readback 为后端附加字段（契约未声明，宽松读取）。 */
export interface RunSummaryDTO {
  entity_counts?: Record<string, number>
  relation_counts?: Record<string, number>
  planned_batches?: number
  confirmed_batches?: number
  confirmed_records?: number
  failed_seq?: number
  skipped?: number
  warnings?: number
  errors?: number
  eligible?: boolean
  stale_reasons?: string[]
  has_baseline?: boolean
  model_cached?: boolean
  model_read_at?: number
  readback?: ReadbackDTO
  [key: string]: unknown
}

/** 回读核对记录（internal/jobs/readback.go）。 */
export interface ReadbackDTO {
  status: 'matched' | 'mismatched' | 'unavailable' | string
  planned_entities?: number
  planned_relations?: number
  readback_entities?: number
  readback_relations?: number
  missing_entities?: string[]
  missing_relations?: string[]
  [key: string]: unknown
}

export interface StepDTO {
  seq: number
  phase: string
  status: string
  source?: string
  started_at: string
  finished_at?: string
  detail?: Record<string, unknown>
}

export interface BatchDTO {
  seq: number
  kind: 'model' | 'entities' | 'relations' | string
  state: 'planned' | 'sending' | 'accepted' | 'rejected' | 'partial' | 'unknown' | string
  planned: number
  confirmed: number
  error_code?: string
  sent_at?: string
  ended_at?: string
}

/** 计划集检索（GET R/results）：planned=true 标注计划集而非成功写入结果。 */
export interface ResultsPageDTO {
  items: Record<string, unknown>[]
  planned: boolean
  next_cursor?: string
}

export interface DiffDTO {
  baseline?: DiffViewDTO
  trial?: DiffViewDTO | null
}

export interface DiffViewDTO {
  has_baseline?: boolean
  available?: boolean
  added?: unknown[]
  removed?: unknown[]
  changed?: unknown[]
  added_count?: number
  removed_count?: number
  changed_count?: number
}

export interface LineageDTO {
  object_id: string
  field?: string
  rule: string
  inputs: {
    source: string
    record?: string
    path?: string
    observed_at: string
    revision: number
    snapshot_id?: string
  }[]
}

export interface TargetDTO {
  id: string
  endpoint: string
  workspace: string
  environment: string
  domain: string
  formal: boolean
  active: boolean
  revision: number
  execution_revision: number
}

/** 凭据状态（GET P/credentials/{owner}）：只有是否已设置与版本，无明文。 */
export interface CredentialStatusDTO {
  configured: boolean
  version?: number
}

/** 配置版本（GET P/versions）：保存时间取 created_at。 */
export interface VersionDTO {
  revision: number
  component: string
  source?: string
  compatibility?: string
  created_at: string
  created_by?: string
  body?: Record<string, unknown>
}

/** 目标列表/运行列表的游标分页信封。 */
export interface PageDTO<T> {
  items: T[]
  next_cursor?: string
}
