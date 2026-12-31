/* model.js：两套 uModel 模型（aiops 是线上 ymall 的当前模型，modelB 是演示“换模型”用的示例模型 B）、
   全局设置的默认值、界面用到的常量。模型内容见 docs/product/umodel-model.md；
   默认映射与合成规则在 adapt.js（结构见 model-adaptation.md）。 */
window.MODEL = (function () {
  'use strict';

  const S = 'string', T = 'time';
  // 实体集：fields 是这类实体的特有字段；id、display_name、environment、source、observed_sources 是公共字段
  const aiopsSets = {
    application: { name: 'aiops.application', label: '应用', tone: 'info', fields: [
      { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'owner', label: '负责人', type: S }, { name: 'status', label: '状态', type: S },
      { name: 'department', label: '部门', type: S }, { name: 'version', label: '版本', type: S }, { name: 'app_code', label: '应用编码', type: S } ] },
    service: { name: 'aiops.service', label: '服务', tone: 'ok', fields: [
      { name: 'service_key', label: '服务名', type: S }, { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'owner', label: '负责人', type: S },
      { name: 'status', label: '状态', type: S }, { name: 'department', label: '部门', type: S }, { name: 'version', label: '版本', type: S },
      { name: 'identity_status', label: '身份状态', type: S }, { name: 'service_name_log', label: '日志里的服务名', type: S },
      { name: 'service_name_metric', label: '指标里的服务名', type: S }, { name: 'service_name_trace', label: 'Trace 里的服务名', type: S },
      { name: 'service_name_alert', label: '告警里的服务名', type: S } ] },
    resource: { name: 'aiops.resource', label: '资源', tone: '', fields: [
      { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'resource_type', label: '资源类型', type: S }, { name: 'owner', label: '负责人', type: S },
      { name: 'status', label: '状态', type: S }, { name: 'ip_address', label: 'IP 地址', type: S }, { name: 'hostname', label: '主机名', type: S },
      { name: 'department', label: '部门', type: S }, { name: 'version', label: '版本', type: S } ] },
    dataset: { name: 'aiops.dataset', label: '数据集', tone: 'warn', fields: [
      { name: 'dataset_kind', label: '数据集种类', type: S }, { name: 'model_name', label: '观测数据集', type: S }, { name: 'endpoint', label: '端点', type: S },
      { name: 'fields', label: '字段', type: 'json_object' }, { name: 'metric_names', label: '指标名', type: 'json_array' } ] },
    alert: { name: 'aiops.alert', label: '告警', tone: 'dark', fields: [
      { name: 'source_event_id', label: '事件 id', type: S }, { name: 'rule_id', label: '规则 id', type: S }, { name: 'severity', label: '级别', type: S },
      { name: 'status', label: '状态', type: S }, { name: 'trigger_time', label: '触发时间', type: T }, { name: 'recover_time', label: '恢复时间', type: T },
      { name: 'tags', label: '标签', type: 'json_object' }, { name: 'evidence_url', label: '证据地址', type: S }, { name: 'correlation_status', label: '服务关联方式', type: S } ] },
  };
  const aiopsRels = [
    { name: 'aiops.application_contains_service', src: 'application', type: 'contains', dst: 'service' },
    { name: 'aiops.application_runs_on_resource', src: 'application', type: 'runs_on', dst: 'resource' },
    { name: 'aiops.service_runs_on_resource', src: 'service', type: 'runs_on', dst: 'resource' },
    { name: 'aiops.service_calls_service', src: 'service', type: 'calls', dst: 'service' },
    { name: 'aiops.service_depends_on_service', src: 'service', type: 'depends_on', dst: 'service' },
    { name: 'aiops.service_has_dataset_dataset', src: 'service', type: 'has_dataset', dst: 'dataset' },
    { name: 'aiops.alert_affects_service', src: 'alert', type: 'affects', dst: 'service' },
    { name: 'aiops.resource_runs_on_resource', src: 'resource', type: 'runs_on', dst: 'resource' },
    { name: 'aiops.resource_belongs_to_application', src: 'resource', type: 'belongs_to', dst: 'application' },
  ];
  const aiopsObserve = [
    { name: 'aiops.log.service', kind: 'log_set', storage: 'aiops.storage.log', endpoint: 'http://log.observe.io' },
    { name: 'aiops.metric.service', kind: 'metric_set', storage: 'aiops.storage.metric', endpoint: 'http://vmauth.observe.io' },
    { name: 'aiops.trace.service', kind: 'trace_set', storage: 'aiops.storage.trace', endpoint: 'http://jaeger.observe.io' },
    { name: 'aiops.alert.service', kind: 'event_set', storage: 'aiops.storage.alert', endpoint: 'http://n9e.observe.io' },
  ];

  // 示例模型 B：把资源拆成虚拟机、K8s 集群、数据库服务器，加业务线和“应用 → 业务线”的关系（model-adaptation.md 第 7 节）
  const modelBSets = {
    application: aiopsSets.application, service: aiopsSets.service, dataset: aiopsSets.dataset, alert: aiopsSets.alert,
    vm: { name: 'aiops.vm', label: '虚拟机', tone: '', fields: [
      { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'hostname', label: '主机名', type: S }, { name: 'ip_address', label: 'IP 地址', type: S },
      { name: 'os_version', label: '操作系统版本', type: S }, { name: 'owner', label: '负责人', type: S }, { name: 'status', label: '状态', type: S },
      { name: 'department', label: '部门', type: S } ] },
    k8s_cluster: { name: 'aiops.k8s_cluster', label: 'K8s 集群', tone: 'info', fields: [
      { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'cluster_name', label: '集群名', type: S }, { name: 'k8s_version', label: 'K8s 版本', type: S },
      { name: 'node_count', label: '节点数', type: S }, { name: 'environment', label: '环境', type: S } ] },
    dbserver: { name: 'aiops.dbserver', label: '数据库服务器', tone: 'warn', fields: [
      { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'db_type', label: '数据库类型', type: S }, { name: 'version', label: '版本', type: S },
      { name: 'port', label: '端口', type: S }, { name: 'owner', label: '负责人', type: S }, { name: 'status', label: '状态', type: S } ] },
    bizline: { name: 'aiops.bizline', label: '业务线', tone: 'dark', fields: [
      { name: 'cmdb_id', label: 'CMDB 设备 id', type: S }, { name: 'app_code', label: '应用编码', type: S }, { name: 'business', label: '业务', type: S },
      { name: 'importance', label: '重要性', type: S } ] },
  };
  const modelBRels = [
    { name: 'aiops.application_contains_service', src: 'application', type: 'contains', dst: 'service' },
    { name: 'aiops.service_calls_service', src: 'service', type: 'calls', dst: 'service' },
    { name: 'aiops.service_has_dataset_dataset', src: 'service', type: 'has_dataset', dst: 'dataset' },
    { name: 'aiops.alert_affects_service', src: 'alert', type: 'affects', dst: 'service' },
    { name: 'aiops.application_runs_on_vm', src: 'application', type: 'runs_on', dst: 'vm' },
    { name: 'aiops.service_runs_on_vm', src: 'service', type: 'runs_on', dst: 'vm' },
    { name: 'aiops.dbserver_runs_on_vm', src: 'dbserver', type: 'runs_on', dst: 'vm' },
    { name: 'aiops.vm_member_of_k8s', src: 'vm', type: 'belongs_to', dst: 'k8s_cluster' },
    { name: 'aiops.application_belongs_to_bizline', src: 'application', type: 'belongs_to', dst: 'bizline' },
  ];

  const MODELS = {
    aiops: { id: 'aiops', title: 'aiops', entitySets: aiopsSets, relations: aiopsRels, observeSets: aiopsObserve },
    modelB: { id: 'modelB', title: '示例模型 B（资源拆三类 + 业务线）', entitySets: modelBSets, relations: modelBRels, observeSets: aiopsObserve },
  };
  for (const m of Object.values(MODELS)) m.relationTypes = Array.from(new Set(m.relations.map(r => r.type)));

  let activeModelId = 'aiops';
  const M = {
    MODELS, modelReadAt: '', // 打开页面时由 app.js 按平移后的采集时刻写入
    generatedFields: ['id', 'environment', 'source', 'observed_sources'],
    commonFieldTypes: { id: S, display_name: S, environment: S, source: S, observed_sources: 'json_array' },
    defaultTraceMarkers: ['/actuator', '/health', '/readyz', '/livez', '/metrics'],
    get activeModel() { return MODELS[activeModelId]; },
    get activeModelId() { return activeModelId; },
    setActiveModel(id) { if (MODELS[id]) activeModelId = id; },
    // 下面几组走 getter：映射配置、页面读到的实体、关系、字段都来自当前激活的模型
    get entitySets() { return MODELS[activeModelId].entitySets; },
    get relations() { return MODELS[activeModelId].relations; },
    get relationTypes() { return MODELS[activeModelId].relationTypes; },
    get observeSets() { return MODELS[activeModelId].observeSets; },
    legalPairs() { return MODELS[activeModelId].relations.map(r => ({ type: r.type, src: r.src, dst: r.dst, element: r.name })); },
    isLegalPair(srcKind, type, dstKind) { return MODELS[activeModelId].relations.some(r => r.type === type && r.src === srcKind && r.dst === dstKind); },
    mappableFields(kind) { return [{ name: 'display_name', label: '名称', type: S }].concat((MODELS[activeModelId].entitySets[kind] || { fields: [] }).fields); },
    kindLabel(kind) { return (MODELS[activeModelId].entitySets[kind] || {}).label || kind; },
    kindTone(kind) { return (MODELS[activeModelId].entitySets[kind] || {}).tone || ''; },

    // ---------- 默认配置 ----------
    subsystems: [
      { id: 'cmdb', name: 'CMDB', title: 'CMDB', source: 'cmdb' },
      { id: 'log', name: '日志（OpenSearch）', title: '日志', source: 'log' },
      { id: 'metric', name: '指标（VictoriaMetrics）', title: '指标', source: 'metric' },
      { id: 'trace', name: 'Trace（Jaeger）', title: 'Trace', source: 'trace' },
      { id: 'alert', name: '告警（夜莺）', title: '告警', source: 'alert' },
    ],
    roles: [
      { id: 'admin', name: '平台管理员', perms: ['conn', 'cfg', 'collect', 'trial', 'write', 'settings', 'users'] },
      { id: 'designer', name: '模型设计者', perms: ['cfg', 'trial'] },
      { id: 'operator', name: '运维人员', perms: ['collect', 'trial', 'write'] },
      { id: 'viewer', name: '只读用户', perms: [] },
    ],
    permNames: { conn: '配置连接和凭据', cfg: '配置采集配置和映射配置', collect: '手动采集', trial: '试算', write: '写入和手动同步', settings: '全局设置', users: '管理用户' },

    defaultSettings() {
      return {
        umodelUrl: 'http://umodel.observe.io', umodelAuth: 'none', umodelToken: '', timeoutSeconds: 20, retries: 3,
        workspaces: [
          { id: 'ymall-test', name: 'ymall 测试', formal: false, state: 'active', note: '写入测试用' },
          { id: 'ymall', name: 'ymall AIOPS', formal: true, state: 'active', note: '线上工作空间，72 个实体' },
          { id: 'demo', name: '演示', formal: false, state: 'active', note: '' },
        ],
        workspace: 'ymall-test', domain: 'aiops', environment: 'prod', batchSize: 100,
        intervalSeconds: 300, retryCount: 0, retryDelaySeconds: 60,
        // 服务身份、保活时间、字段归属都在合成规则里（model-adaptation.md 第 4 节）
        composeRules: window.ADAPT.defaultComposeRules(activeModelId),
        retentionDays: 90,
        users: [{ name: 'admin', role: 'admin', note: '平台管理员' }, { name: 'designer', role: 'designer', note: '模型设计者' },
                { name: 'ops', role: 'operator', note: '运维人员' }, { name: 'viewer', role: 'viewer', note: '只读用户' }],
      };
    },

    defaultSubsystems(t) {
      const now = activeModelId;
      const base = {
        cmdb: {
          status: 'collected', dataTime: t, collectSeconds: null, collectError: null,
          connection: { url: 'http://cmdb.observe.io', auth: 'login', hasCredentials: true, loginPath: '/api/v1/auth/login', tokenPath: 'data.token', timeoutSeconds: 20, retries: 3 },
          collect: { include: [54, 59, 60, 55, 56, 57, 58] },
          savedAt: { collect: t, mapping: t },
        },
        log: {
          status: 'collected', dataTime: t, collectSeconds: 1, collectError: null,
          connection: { url: 'http://log.observe.io', hasCredentials: true, indexPattern: 'app-log-*', serviceField: 'service_name', timeField: 'timestamp',
                        filters: [{ key: 'app_id', value: 'mall' }, { key: 'env.keyword', value: 'prod' }], lookbackSeconds: 86400,
                        maxFields: 2000, pageSize: 100, maxPages: 100, timeoutSeconds: 20, retries: 3 },
          collect: { excludeServices: [] },
          savedAt: { collect: t, mapping: t },
        },
        metric: {
          status: 'collected', dataTime: t, collectSeconds: 0.12, collectError: null,
          connection: { url: 'http://vmauth.observe.io', auth: 'basic', hasCredentials: true, apiPrefix: '/api/v1', timeoutSeconds: 20, retries: 3, maxResponseBytes: 32000000 },
          params: { selectors: ['{__name__=~"app:.*",app_id="mall",env="prod",namespace="shopping"}'], lookbackSeconds: 3600, maxSeries: 20000, maxMetrics: 2000, readMetadata: false,
                    queryLabels: [{ key: 'app_id', value: 'mall' }, { key: 'env', value: 'prod' }, { key: 'namespace', value: 'shopping' }] },
          collect: { excludeServices: [] },
          savedAt: { collect: t, mapping: t },
        },
        trace: {
          status: 'collected', dataTime: t, collectSeconds: 27.1, collectError: null,
          connection: { url: 'http://jaeger.observe.io', auth: 'none', username: '', password: '', token: '', lookbackSeconds: 86400, maxServices: 200, traceLimitPerService: 100,
                        fallbackToSpans: true, timeoutSeconds: 20, retries: 3 },
          collect: { excludeServices: ['jaeger'] },
          savedAt: { collect: t, mapping: t },
        },
        alert: {
          status: 'collected', dataTime: t, collectSeconds: 0.52, collectError: null,
          connection: { url: 'http://n9e.observe.io', auth: 'login', hasCredentials: true, loginPath: '/api/n9e/auth/login', tokenPath: 'dat.access_token',
                        collectActive: true, collectHistory: true, lookbackSeconds: 86400, overlapSeconds: 300, pageSize: 100, timeoutSeconds: 20, retries: 3 },
          collect: { excludeRules: [] },
          savedAt: { collect: t, mapping: t },
        },
      };
      const out = {};
      for (const [src, v] of Object.entries(base)) out[src] = Object.assign({}, v, { mapping: window.ADAPT.defaultMapping(now, src) });
      return out;
    },
  };
  return M;
})();
