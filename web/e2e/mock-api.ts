import type { Page, Route } from '@playwright/test'

/**
 * e2e 共享 mock 后端：page.route 拦截 /api/v1/*（Gate A 默认建议 6）。
 * 有状态：连接是否已配置、采集/试算调用计数（用于 202 → 轮询 → 终态曲线）、412 一次性注入。
 */

export interface MockState {
  connectionConfigured: boolean
  sessionValid: boolean
  expireNext: boolean
  collectCalls: number
  trialCalls: number
  selectionPUTs: number
  mappingPUTs: number
  syncRunPosts: number
  failFirstMappingPUT: boolean
  trialEligible: boolean
  /** 已保存的采集配置（空数组 = 未勾选过，采集配置页从零开始）。 */
  selectionSaved: number[]
  /** 置 true 时下一次 POST collections 返回 409 JOB_BUSY（409 打开当前任务用例）。 */
  busyCollections: boolean
}

export interface LoggedRequest {
  method: string
  path: string
  query: string
  ifMatch?: string
  idempotencyKey?: string
  ifModelMatch?: string
  ifSnapshotMatch?: string
}

export interface MockApi {
  state: MockState
  /** 全部被拦截的请求（method/path/query + 条件头），供断言「发过/没发过」与离页停止。 */
  requests: LoggedRequest[]
}

const session = {
  user: { id: 'u1', login: 'admin', role: 'admin', enabled: true, version: 1 },
  expires_at: '2027-01-02T00:00:00Z',
  csrf_token: 'csrf-1',
  active_target_id: 't1',
}

const target = {
  id: 't1', endpoint: 'http://umodel.test', workspace: 'ymall-test', environment: 'prod',
  domain: 'aiops', formal: false, active: true, revision: 12, execution_revision: 12,
}

const snapshot = {
  id: 'snap-1', source: 'cmdb', generation: 1, observed_at: '2026-12-28T22:40:00Z', current: true,
  catalog: { items: [{ name: 'app_code', label: '应用编码', type: 'text', group: 'field_values' }] },
  meta: { counts: { devices: 7, relations: 8, device_models: 5, relation_types: 4, common_fields: 2, category_tree: 3 } },
}

const devices = {
  items: Array.from({ length: 7 }, (_, i) => ({
    id: 54 + i,
    cmdb_id: `C-${54 + i}`,
    name: `设备-${54 + i}`,
    model_id: i === 0 ? 22 : 19,
    model_name: i === 0 ? '应用系统' : 'K8s集群',
    model_category: i === 0 ? 'marketing_system' : 'k8s',
    status: 'online',
    field_values: i === 0 ? { app_code: 'mall' } : {},
    tags: [],
  })),
}

const relations = {
  items: [
    { id: 117, relation_type: 'belongs_to', source_device_id: 59, target_device_id: 54, status: 'active' },
    { id: 118, relation_type: 'runs_on', source_device_id: 54, target_device_id: 55, status: 'active' },
  ],
}

const relationTypes = {
  items: [
    { id: 1, name: '包含', code: 'contains', is_active: true, description: '' },
    { id: 2, name: '运行于', code: 'runs_on', is_active: true, description: '' },
    { id: 3, name: '归属', code: 'belongs_to', is_active: true, description: '' },
    { id: 4, name: '数据集', code: 'has_dataset', is_active: true, description: '' },
  ],
}

const connection = {
  url: 'http://cmdb.test', auth: 'login', timeout_seconds: 20, retries: 3,
  options: { login_path: '/api/v1/auth/login', token_path: 'data.token' },
}

const mapping = {
  entities: [
    { record: '22', entityType: 'application' },
    { record: '*', entityType: 'resource' },
  ],
  keys: {
    application: { mode: 'template', template: 'cmdb:{id}' },
    resource: { mode: 'template', template: 'cmdb:{id}' },
    service: { mode: 'paths', paths: ['field_values.service_name'], normalize: true },
  },
  fields: {
    application: [{ name: 'app_code', mode: 'paths', paths: ['field_values.app_code'], required: true }],
    resource: [{ name: 'display_name', mode: 'paths', paths: ['name'] }],
  },
  relations: [{ from: 'contains', type: 'contains', attrs: {} }],
}

const model = {
  fingerprint: 'fp-full-1', compatibility: 'compat-1', read_at: '2026-12-28T20:00:00Z', cached: false,
  document: {
    data: [
      { name: 'aiops.application', kind: 'entity_set', label: '应用', fields: [{ name: 'display_name', label: '显示名称', type: 'string' }, { name: 'app_code', label: '应用编码', type: 'string' }] },
      { name: 'aiops.service', kind: 'entity_set', label: '服务', fields: [{ name: 'service_key', label: '服务名', type: 'string' }] },
      { name: 'aiops.resource', kind: 'entity_set', label: '资源', fields: [{ name: 'display_name', label: '显示名称', type: 'string' }] },
      { name: 'l1', kind: 'entity_set_link', src: 'aiops.application', dst: 'aiops.service', relation_type: 'contains' },
      { name: 'l2', kind: 'entity_set_link', src: 'aiops.application', dst: 'aiops.resource', relation_type: 'runs_on' },
      { name: 'l3', kind: 'entity_set_link', src: 'aiops.resource', dst: 'aiops.resource', relation_type: 'runs_on' },
      { name: 'l4', kind: 'entity_set_link', src: 'aiops.service', dst: 'aiops.dataset', relation_type: 'has_dataset' },
      { name: 'l5', kind: 'entity_set_link', src: 'aiops.alert', dst: 'aiops.service', relation_type: 'affects' },
    ],
  },
}

const trial = {
  id: 'tr-1', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
  trigger_type: 'manual', kind: 'trial', status: 'succeeded', phase: 'finish', write_state: 'none',
  created_at: '2026-12-28T23:10:00Z', execution_revision: 12,
  sources: [{ source: 'cmdb', generation: 1, snapshot_id: 'snap-1', ok: true, count: 7 }],
  summary: {
    entity_counts: { 'aiops.application': 1 }, relation_counts: { 'aiops.relation': 7 },
    skipped: 1, warnings: 7, errors: 0, eligible: true, stale_reasons: [],
  },
}

export function installMockApi(page: Page, overrides: Partial<MockState> = {}): MockApi {
  const state: MockState = {
    connectionConfigured: true,
    sessionValid: true,
    expireNext: false,
    collectCalls: 0,
    trialCalls: 0,
    selectionPUTs: 0,
    mappingPUTs: 0,
    syncRunPosts: 0,
    failFirstMappingPUT: false,
    trialEligible: true,
    selectionSaved: [54, 55, 56, 57, 58, 59, 60],
    busyCollections: false,
    ...overrides,
  }
  const requests: LoggedRequest[] = []

  async function handle(route: Route): Promise<void> {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname.replace(/^\/api\/v1/, '') || '/'
    const query = url.search
    requests.push({
      method: req.method(),
      path,
      query,
      ifMatch: req.headers()['if-match'],
      idempotencyKey: req.headers()['idempotency-key'],
      ifModelMatch: req.headers()['if-model-match'],
      ifSnapshotMatch: req.headers()['if-snapshot-match'],
    })

    const json = (status: number, body: unknown, etag?: string): ReturnType<Route['fulfill']> =>
      route.fulfill({
        status,
        contentType: 'application/json',
        headers: etag ? { etag } : {},
        body: JSON.stringify(body),
      })
    const fail = (status: number, code: string, message: string, details?: Record<string, unknown>): ReturnType<Route['fulfill']> =>
      json(status, { code, message, request_id: 'req-e2e', details })

    // 会话。
    if (path === '/session') {
      if (req.method() === 'POST') {
        state.sessionValid = true
        return json(200, session)
      }
      if (req.method() === 'GET') {
        return state.sessionValid ? json(200, session) : fail(401, 'LOGIN_REQUIRED', '未登录')
      }
      state.sessionValid = false
      return json(204, {})
    }
    // expireNext 只作用于「目标请求」：排除发现页 onMounted 的尾部 records 预取——
    // 该请求若在置位后恰好到达，会抢先消耗 401 使 SourceLayout 卸载、导航元素消失
    // （session.spec 曾经 flaky 的根因）。用例语义不变：导航后的首个业务请求吃到 401。
    if (state.expireNext && !path.endsWith('/records')) {
      state.expireNext = false
      return fail(401, 'LOGIN_REQUIRED', '会话已过期')
    }
    if (path === '/targets' && req.method() === 'GET') return json(200, { items: [target] }, '"12"')
    if (path === '/users') return json(200, { items: [session.user] })
    if (path.includes('/credentials/')) return json(200, { configured: true, version: 2 })
    if (path === '/targets/t1/model') return json(200, model, '"12"')

    // 连接。
    if (path === '/targets/t1/sources/cmdb/connection') {
      if (req.method() === 'GET') {
        return state.connectionConfigured ? json(200, connection, '"12"') : fail(404, 'NOT_FOUND', '来源尚未配置连接')
      }
      state.connectionConfigured = true
      return json(200, { revision: 13 }, '"13"')
    }
    if (path === '/targets/t1/sources/cmdb/test' && req.method() === 'POST') {
      return json(200, { ok: true, issues: [], latency_ms: 12 })
    }
    if (path === '/targets/t1/sources/cmdb/collections' && req.method() === 'POST') {
      state.collectCalls += 1
      if (state.busyCollections) {
        return fail(409, 'JOB_BUSY', '存在进行中的任务，提交被拒绝')
      }
      return route.fulfill({
        status: 202,
        contentType: 'application/json',
        headers: { etag: '"13"' },
        body: JSON.stringify({ run_id: 'rc-1', target_id: 't1', status: 'queued' }),
      })
    }

    // 快照与记录。
    if (path === '/targets/t1/sources/cmdb/snapshot') return json(200, snapshot, '"12"')
    if (path.startsWith('/targets/t1/sources/cmdb/snapshots/snap-1/records')) {
      const kind = query.match(/kind=([a-z_]+)/)?.[1] ?? 'devices'
      if (kind === 'devices') return json(200, devices)
      if (kind === 'relations') return json(200, relations)
      if (kind === 'relation_types') return json(200, relationTypes)
      return json(200, { items: [], next_cursor: undefined })
    }

    // 采集配置。
    if (path === '/targets/t1/sources/cmdb/selection') {
      if (req.method() === 'GET') return json(200, { include_device_ids: state.selectionSaved }, '"12"')
      state.selectionPUTs += 1
      state.selectionSaved = (req.postDataJSON() as { include_device_ids: number[] }).include_device_ids ?? []
      return json(200, { revision: 13 }, '"13"')
    }

    // 映射配置。
    if (path === '/targets/t1/sources/cmdb/mapping') {
      if (req.method() === 'GET') return json(200, mapping, '"12"')
      state.mappingPUTs += 1
      if (state.failFirstMappingPUT && state.mappingPUTs === 1) {
        return fail(412, 'REVISION_MISMATCH', '模型已变化，请重新读取后提交', { changed: 'model' })
      }
      return json(200, { revision: 14 }, '"14"')
    }
    if (path === '/targets/t1/sources/cmdb/preview' && req.method() === 'POST') {
      return json(200, {
        counts: { entities: 7, skipped: 1, warnings: 7 },
        examples: [{ record: 'device:54', kind: 'application', key: 'cmdb:54', fields: { app_code: 'mall', display_name: '设备-54' } }],
        issues: [{ level: 'info', code: 'RELATION_SKIPPED', record: 'relation:117', path: 'belongs_to', message: '另一端不在采集范围内' }],
      })
    }

    // 版本时间线。
    if (path === '/targets/t1/versions') {
      return json(200, { items: [{ revision: 12, component: query.includes('mapping') ? 'mapping' : 'selection', source: 'cmdb', created_at: '2026-12-28T23:10:00Z' }] })
    }

    // 试算。
    if (path === '/targets/t1/trials' && req.method() === 'POST') {
      state.trialCalls += 1
      return json(202, { run_id: 'tr-new', target_id: 't1', status: 'queued' })
    }
    if (path === '/targets/t1/runs' && query.includes('kind=trial')) {
      const latest = state.trialCalls > 0
        ? { ...trial, id: 'tr-new', summary: { ...trial.summary, eligible: state.trialEligible } }
        : { ...trial, summary: { ...trial.summary, eligible: state.trialEligible } }
      return json(200, { items: [latest] })
    }
    if (path === '/targets/t1/runs' && query.includes('kind=collection')) {
      // 页头「上次采集用时」：最近一次成功的采集 run（含 started_at/finished_at）。
      return json(200, {
        items: [{
          id: 'rc-last', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
          trigger_type: 'manual', kind: 'collection', status: 'succeeded', phase: 'finish', write_state: 'none',
          created_at: '2026-12-28T22:30:00Z', started_at: '2026-12-28T22:30:00Z', finished_at: '2026-12-28T22:30:26Z',
          execution_revision: 12,
        }],
      })
    }
    if (path === '/targets/t1/runs' && query.includes('kind=sync')) {
      return json(200, { items: [] })
    }
    if (path === '/targets/t1/runs') {
      // 无 kind 过滤（409 JOB_BUSY 定位当前任务）：返回一轮进行中的 sync。
      return json(200, {
        items: [{
          id: 'r-live', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
          trigger_type: 'manual', kind: 'sync', status: 'running', phase: 'collect', write_state: 'none',
          created_at: '2027-01-01T00:00:00Z', execution_revision: 12,
        }],
      })
    }
    if (path === '/targets/t1/runs/tr-new') {
      // 第一次轮询 running，第二次起终态。
      const calls = requests.filter((r) => r.path === '/targets/t1/runs/tr-new').length
      if (calls <= 1) return json(200, { ...trial, id: 'tr-new', status: 'running', phase: 'collect' })
      return json(200, { ...trial, id: 'tr-new', summary: { ...trial.summary, eligible: state.trialEligible } })
    }
    if (path === '/targets/t1/runs/rc-1') {
      const calls = requests.filter((r) => r.path === '/targets/t1/runs/rc-1').length
      if (calls <= 1) {
        return json(200, { id: 'rc-1', target_id: 't1', kind: 'collection', trigger_type: 'manual', status: 'running', phase: 'collect', write_state: 'none', created_at: '2026-12-28T23:00:00Z', execution_revision: 12 })
      }
      return json(200, {
        id: 'rc-1', target_id: 't1', kind: 'collection', trigger_type: 'manual', status: 'succeeded', phase: 'finish',
        write_state: 'none', created_at: '2026-12-28T23:00:00Z', started_at: '2026-12-28T22:30:00Z', finished_at: '2026-12-28T22:30:26Z',
        execution_revision: 12,
        sources: [{ source: 'cmdb', generation: 1, snapshot_id: 'snap-1', ok: true, count: 7 }],
      })
    }
    if (path.startsWith('/targets/t1/runs/tr-new/results') || path.startsWith('/targets/t1/runs/tr-1/results')) {
      if (query.includes('part=relations')) return json(200, { items: [{ __relation_type__: 'runs_on', __src_entity_id__: 'a', __dest_entity_id__: 'b', evidence_url: 'http://cmdb.test/devices/54' }], planned: true })
      return json(200, { items: [{ __entity_type__: 'aiops.application', __entity_id__: 'e-54', display_name: '设备-54', source: 'cmdb', app_code: 'mall' }], planned: true })
    }
    if (path.includes('/issues')) return json(200, { items: [{ level: 'info', code: 'RELATION_SKIPPED', record: 'relation:117', path: 'belongs_to', message: '另一端不在采集范围内' }] })

    // 确认写入。
    if (path === '/targets/t1/sync-runs' && req.method() === 'POST') {
      state.syncRunPosts += 1
      return json(202, { run_id: 'r-9', target_id: 't1', status: 'queued' })
    }
    if (path === '/targets/t1/runs/r-live') {
      return json(200, {
        id: 'r-live', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
        trigger_type: 'manual', kind: 'sync', status: 'running', phase: 'collect', write_state: 'none',
        created_at: '2027-01-01T00:00:00Z', execution_revision: 12,
      })
    }
    if (path === '/targets/t1/runs/r-9') {
      return json(200, {
        id: 'r-9', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
        trigger_type: 'manual', kind: 'sync', status: 'succeeded', phase: 'finish', write_state: 'complete',
        created_at: '2027-01-01T00:00:00Z', finished_at: '2027-01-01T00:00:32Z', execution_revision: 12,
        summary: { planned_batches: 2, confirmed_batches: 2, confirmed_records: 14, readback: { status: 'matched', planned_entities: 7, planned_relations: 7, readback_entities: 7, readback_relations: 7 } },
      })
    }
    if (path === '/targets/t1/runs/r-partial') {
      return json(200, {
        id: 'r-partial', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
        trigger_type: 'manual', kind: 'sync', status: 'partial', phase: 'finish', write_state: 'partial',
        created_at: '2027-01-01T00:00:00Z', finished_at: '2027-01-01T00:00:32Z', execution_revision: 12, error_code: 'BATCH_REJECTED',
        summary: { planned_batches: 13, confirmed_batches: 10, confirmed_records: 1000, failed_seq: 11, readback: { status: 'unavailable' } },
      })
    }
    if (path.startsWith('/targets/t1/runs/r-9/') || path.startsWith('/targets/t1/runs/r-partial/')) {
      if (path.endsWith('/steps')) return json(200, { items: [{ seq: 1, phase: 'collect', status: 'succeeded', source: 'cmdb', started_at: '2027-01-01T00:00:01Z' }] })
      if (path.endsWith('/batches')) return json(200, { items: [{ seq: 1, kind: 'entities', state: 'accepted', planned: 7, confirmed: 7 }, { seq: 2, kind: 'relations', state: 'rejected', planned: 7, confirmed: 6, error_code: 'BATCH_REJECTED' }] })
      if (path.endsWith('/diff')) return json(200, { baseline: { has_baseline: false }, trial: null })
      return json(200, { items: [] })
    }

    return fail(404, 'NOT_FOUND', `e2e mock 未覆盖 ${req.method()} ${path}`)
  }

  void page.route('**/api/v1/**', handle)
  return { state, requests }
}

/** 已登录状态直接注入 sessionStorage 无关——平台会话走 cookie + GET /session，mock 恒 200 即视为已登录。 */
export async function gotoSource(page: Page, path: string): Promise<void> {
  await page.goto(path)
  await page.waitForURL(path)
}
