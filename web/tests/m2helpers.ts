import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import ElementPlus from 'element-plus'
import type { Component } from 'vue'
import { resetSourceInteractions, setSourceInteractions } from '@/views/source-interactions'
import { stubFetch, type RouteStub } from './helpers'

/** M2 五页共用夹具：单目标 t1（修订 12）、快照 snap-1、selection [54]、默认映射、在线模型。 */
export const sessionBody = {
  user: { id: 'u1', login: 'admin', role: 'admin', enabled: true, version: 1 },
  expires_at: '2027-01-02T00:00:00Z',
  csrf_token: 'csrf-1',
  active_target_id: 't1',
}

export const target = {
  id: 't1',
  endpoint: 'http://umodel.test',
  workspace: 'ymall-test',
  environment: 'prod',
  domain: 'aiops',
  formal: false,
  active: true,
  revision: 12,
  execution_revision: 12,
}

export const connectionBody = {
  url: 'http://cmdb.test',
  auth: 'login',
  timeout_seconds: 20,
  retries: 3,
  options: { login_path: '/api/v1/auth/login', token_path: 'data.token' },
}

export const snapshotBody = {
  id: 'snap-1',
  source: 'cmdb',
  generation: 1,
  observed_at: '2026-12-28T22:40:00Z',
  current: true,
  catalog: {
    items: [
      { name: 'app_code', label: '应用编码', type: 'text', group: 'field_values' },
      { name: 'hostname', label: '主机名', type: 'text', group: 'field_values' },
    ],
  },
  meta: { counts: { devices: 2, relations: 2, device_models: 2, relation_types: 3, common_fields: 2, category_tree: 1 } },
}

export const selectionBody = { include_device_ids: [54] }

export const mappingBody = {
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
    application: [
      { name: 'display_name', mode: 'paths', paths: ['name'] },
      { name: 'app_code', mode: 'paths', paths: ['field_values.app_code'], required: true },
    ],
    resource: [{ name: 'display_name', mode: 'paths', paths: ['name'] }],
  },
  relations: [
    { from: 'contains', type: 'contains', attrs: { evidence_url: { mode: 'template', template: '{url}/devices/{source_device_id}' } } },
    { from: 'runs_on', type: 'runs_on', attrs: { evidence_url: { mode: 'template', template: '{url}/devices/{source_device_id}' } } },
    { from: 'belongs_to', type: '', attrs: {} },
  ],
}

export const modelBody = {
  fingerprint: 'fp-full-1',
  compatibility: 'compat-1',
  read_at: '2026-12-28T20:00:00Z',
  cached: false,
  document: {
    data: [
      {
        name: 'aiops.application', kind: 'entity_set', label: '应用',
        fields: [
          { name: 'display_name', label: '显示名称', type: 'string' },
          { name: 'app_code', label: '应用编码', type: 'string' },
        ],
      },
      {
        name: 'aiops.service', kind: 'entity_set', label: '服务',
        fields: [{ name: 'service_key', label: '服务名', type: 'string' }],
      },
      {
        name: 'aiops.resource', kind: 'entity_set', label: '资源',
        fields: [{ name: 'display_name', label: '显示名称', type: 'string' }],
      },
      { name: 'aiops.application_contains_service', kind: 'entity_set_link', src: 'aiops.application', dst: 'aiops.service', relation_type: 'contains' },
      { name: 'aiops.application_runs_on_resource', kind: 'entity_set_link', src: 'aiops.application', dst: 'aiops.resource', relation_type: 'runs_on' },
      { name: 'aiops.resource_belongs_to_application', kind: 'entity_set_link', src: 'aiops.resource', dst: 'aiops.application', relation_type: 'belongs_to' },
      { name: 'aiops.service_has_dataset_dataset', kind: 'entity_set_link', src: 'aiops.service', dst: 'aiops.dataset', relation_type: 'has_dataset' },
      { name: 'aiops.alert_affects_service', kind: 'entity_set_link', src: 'aiops.alert', dst: 'aiops.service', relation_type: 'affects' },
    ],
  },
}

export const devicesBody = {
  items: [
    {
      id: 54, cmdb_id: 'C-54', name: '电子商城', model_id: 22, model_name: '应用系统',
      model_category: 'marketing', status: 'online', field_values: { app_code: 'mall' }, tags: ['生产'],
    },
    {
      id: 59, cmdb_id: 'C-59', name: 'jm-poc', model_id: 19, model_name: 'K8s集群',
      model_category: 'k8s', status: 'online', field_values: {}, tags: [],
    },
  ],
}

export const relationsBody = {
  items: [
    { id: 117, relation_type: 'belongs_to', source_device_id: 59, target_device_id: 54, status: 'active' },
    { id: 118, relation_type: 'contains', source_device_id: 54, target_device_id: 59, status: 'active' },
  ],
}

export const relationTypesBody = {
  items: [
    { id: 1, name: '包含', code: 'contains', is_active: true, description: '' },
    { id: 2, name: '运行于', code: 'runs_on', is_active: true, description: '' },
    { id: 3, name: '数据集', code: 'has_dataset', is_active: true, description: '' },
  ],
}

export function trialBody(overrides: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    id: 'tr-1', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
    trigger_type: 'manual', kind: 'trial', status: 'succeeded', phase: 'finish', write_state: 'none',
    created_at: '2026-12-28T23:10:00Z', execution_revision: 12,
    sources: [{ source: 'cmdb', generation: 1, snapshot_id: 'snap-1', ok: true, count: 7 }],
    summary: {
      entity_counts: { application: 1 }, relation_counts: { runs_on: 6, belongs_to: 1 },
      skipped: 1, warnings: 0, errors: 0, eligible: true, stale_reasons: [],
      readback: undefined,
    },
    ...overrides,
  }
}

/** 最近一次成功采集 run（发现页页头「上次采集用时」：26 秒）。 */
export const lastCollectBody: Record<string, unknown> = {
  id: 'rc-last', target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
  trigger_type: 'manual', kind: 'collection', status: 'succeeded', phase: 'finish', write_state: 'none',
  created_at: '2026-12-28T22:30:00Z', started_at: '2026-12-28T22:30:00Z', finished_at: '2026-12-28T22:30:26Z',
  execution_revision: 12,
}

/** 进行中的 sync run（409 JOB_BUSY「查看当前任务」定位目标）。 */
export function runningRunBody(id = 'r-live'): Record<string, unknown> {
  return {
    id, target_id: 't1', workspace: 'ymall-test', environment: 'prod', revision: 12,
    trigger_type: 'manual', kind: 'sync', status: 'running', phase: 'collect', write_state: 'none',
    created_at: '2026-12-31T12:00:00Z', execution_revision: 12,
  }
}

/** 五页共享基线路由（未覆盖的请求回 404 信封，便于断言「未发出」）。 */
export function m2Routes(overrides: RouteStub[] = []): RouteStub[] {
  const base: RouteStub[] = [
    // records 路由放在 snapshot 之前：'snapshots/...' 字符串包含 'snapshot'，顺序决定匹配。
    { method: 'GET', url: 'kind=devices', status: 200, body: devicesBody },
    { method: 'GET', url: 'kind=relations&', status: 200, body: relationsBody },
    { method: 'GET', url: 'kind=relation_types', status: 200, body: relationTypesBody },
    { method: 'GET', url: '/targets?limit=100', status: 200, body: { items: [target] }, etag: '"12"' },
    { method: 'GET', url: '/sources/cmdb/connection', status: 200, body: connectionBody, etag: '"12"' },
    { method: 'GET', url: '/credentials/cmdb', status: 200, body: { configured: true, version: 2 } },
    { method: 'GET', url: '/sources/cmdb/snapshot', status: 200, body: snapshotBody, etag: '"12"' },
    { method: 'GET', url: '/sources/cmdb/selection', status: 200, body: selectionBody, etag: '"12"' },
    { method: 'GET', url: '/sources/cmdb/mapping', status: 200, body: mappingBody, etag: '"12"' },
    { method: 'GET', url: '/model', status: 200, body: modelBody, etag: '"12"' },
    { method: 'GET', url: 'kind=trial&limit=1', status: 200, body: { items: [trialBody()] } },
    { method: 'GET', url: 'kind=collection&limit=1', status: 200, body: { items: [lastCollectBody] } },
    { method: 'GET', url: 'component=selection&source=cmdb', status: 200, body: { items: [{ revision: 12, component: 'selection', source: 'cmdb', created_at: '2026-12-28T23:00:00Z' }] } },
    { method: 'GET', url: 'component=mapping&source=cmdb', status: 200, body: { items: [{ revision: 12, component: 'mapping', source: 'cmdb', created_at: '2026-12-28T23:10:00Z' }] } },
  ]
  return [...base, ...overrides]
}

/** 挂载来源页面：独立 router（含目标路径），pinia 与 ElementPlus。 */
export async function mountSourcePage(component: Component, path = '/sources/cmdb/discover'): Promise<{ wrapper: ReturnType<typeof mount>; router: Router }> {
  setActivePinia(createPinia())
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', component: { template: '<div />' } },
      { path: '/sources/cmdb/discover', component },
      { path: '/sources/cmdb/collect', component },
      { path: '/sources/cmdb/mapping', component },
      { path: '/sources/cmdb/input', component },
      { path: '/sync', component: { template: '<div />' } },
      { path: '/sync/:runId', component },
    ],
  })
  await router.push(path)
  await router.isReady()
  const wrapper = mount(component, { global: { plugins: [router, ElementPlus] } })
  await flushPromises()
  return { wrapper, router }
}

/** 交互替身：默认无弹窗（成功/确认路径可直接走）；openTask 控制 409 JOB_BUSY 确认框。 */
export function stubInteractionsConfirm(value: string | null, openTask = false): void {
  setSourceInteractions({
    confirmWrite: async () => value,
    confirmProceed: async () => true,
    confirmOpenCurrentTask: async () => openTask,
  })
}

export function resetM2Interactions(): void {
  resetSourceInteractions()
}

export { stubFetch }
