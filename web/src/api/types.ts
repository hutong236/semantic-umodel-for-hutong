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

/** uModel 模型（GET P/model）。document 为查询响应完整副本（elements 提取见 modelElements）。 */
export interface ModelDTO {
  fingerprint: string
  compatibility: string
  read_at: string
  cached: boolean
  document: {
    data?: ModelElementDTO[]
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

/** 由模型副本 document 提取元素列表（data/items/elements/result 顺序兜底）。 */
export function modelElements(model: ModelDTO | null): ModelElementDTO[] {
  const doc = model?.document
  if (!doc) return []
  for (const key of ['data', 'items', 'elements', 'result'] as const) {
    const value = doc[key]
    if (Array.isArray(value)) return value as ModelElementDTO[]
  }
  return []
}

export function parseModel(model: ModelDTO | null): ParsedModel {
  const entitySets: ParsedModel['entitySets'] = []
  const links: ParsedModel['links'] = []
  for (const el of modelElements(model)) {
    if (el.kind === 'entity_set') {
      const name = el.name ?? ''
      const short = name.startsWith('aiops.') ? name.slice('aiops.'.length) : name
      entitySets.push({
        name,
        short,
        label: el.label ?? short,
        fields: (el.fields ?? []).map((f) => ({ name: f.name, label: f.label ?? f.name, type: f.type ?? '' })),
      })
    } else if (el.kind === 'entity_set_link') {
      links.push({ name: el.name ?? '', type: el.relation_type ?? '', src: el.src ?? '', dst: el.dst ?? '' })
    }
  }
  return { entitySets, links }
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
